package api

import (
	"net/http"
	"strconv"
	"time"

	"campus-backend/internal/db"
	"campus-backend/internal/geo"
	"campus-backend/internal/model"
	"campus-backend/internal/security"
	"campus-backend/internal/storage"
	"campus-backend/internal/store"
)

func itoa(n int) string { return strconv.Itoa(n) }

// listListings: pass near_lat + near_lng together to sort nearest-first and get
// a distance_km on each; add radius_km to also drop anything further away.
func (s *Server) listListings(w http.ResponseWriter, r *http.Request) error {
	q := newQuery(r)
	f := store.ListingSearch{
		MaxPrice: q.optInt("max_price"),
		MaxWalk:  q.optInt("max_walk"),
		RoomType: q.str("room_type"),
		Q:        q.str("q"),
		NearLat:  q.optFloat("near_lat"),
		NearLng:  q.optFloat("near_lng"),
		RadiusKM: q.optFloat("radius_km"),

		Amenities:            r.URL.Query()["amenity"],
		VerifiedOnly:         q.str("verified") == "1",
		VerifiedLandlordOnly: q.str("landlord_verified") == "1",
		Water:                q.str("water"),
		Power:                q.str("power"),
		Country:              q.str("country"),
	}
	schoolID := q.optInt("school_id")
	if err := q.err(); err != nil {
		return err
	}
	switch f.Water {
	case "", "any", "tap", "borehole", "well", "running":
	default:
		return httpErr(http.StatusUnprocessableEntity, "water must be tap, borehole, well or running")
	}
	switch f.Power {
	case "", "any", "always", "most":
	default:
		return httpErr(http.StatusUnprocessableEntity, "power must be always or most")
	}
	// ?school_id=N measures every listing against that school: results come back
	// nearest-first with distance_km set (an explicit near_lat/near_lng wins).
	if f.Country == "" && schoolID != nil { // homes near a school are in that school's country
		if sc, err := store.SchoolByID(r.Context(), s.DB.Executor, *schoolID); err == nil && sc != nil {
			f.Country = sc.Country
		}
	}
	if f.NearLat == nil || f.NearLng == nil {
		lat, lng, err := s.schoolOrigin(r.Context(), schoolID)
		if err != nil {
			return err
		}
		f.NearLat, f.NearLng = lat, lng
	}
	listings, err := store.SearchListings(r.Context(), s.DB.Executor, f)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, listings)
	return nil
}

func (s *Server) getListing(w http.ResponseWriter, r *http.Request) error {
	id, err := pathInt(r, "listing_id")
	if err != nil {
		return err
	}
	q := newQuery(r)
	schoolID := q.optInt("school_id")
	if err := q.err(); err != nil {
		return err
	}
	l, err := store.ListingByID(r.Context(), s.DB.Executor, id)
	if err != nil {
		return err
	}
	if l == nil || (l.Status != model.ListingApproved && !s.canManageListing(r, l)) {
		return httpErr(http.StatusNotFound, "Listing not found")
	}
	// ?school_id=N adds distance_km from that school to this listing.
	lat, lng, err := s.schoolOrigin(r.Context(), schoolID)
	if err != nil {
		return err
	}
	if lat != nil && lng != nil && l.Latitude != nil && l.Longitude != nil {
		km := geo.Round2(geo.HaversineKM(*lat, *lng, *l.Latitude, *l.Longitude))
		l.DistanceKM = &km
	}
	if err := s.attachChecklist(r, l); err != nil {
		return err
	}
	s.countView(r, l)
	writeJSON(w, http.StatusOK, l)
	return nil
}

// createListing: admins create published listings with every field (seed/ops tooling);
// any other signed-in user posts their own apartment, which waits for admin review
// (see user_listings.go).
func (s *Server) createListing(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	if !can(user, PermListings) {
		return s.postUserListing(w, r, user)
	}
	p := struct {
		Title                string   `json:"title" validate:"required"`
		Type                 string   `json:"type" validate:"required"`
		PricePer             int      `json:"price_per" validate:"required"`
		Total                int      `json:"total" validate:"required"`
		UtilitiesMonthly     int      `json:"utilities_monthly"`
		Deposit              int      `json:"deposit" validate:"required"`
		Walk                 int      `json:"walk" validate:"required"`
		Latitude             *float64 `json:"latitude"`
		Longitude            *float64 `json:"longitude"`
		Rating               float64  `json:"rating"`
		Reviews              int      `json:"reviews"`
		Verified             bool     `json:"verified"`
		Hot                  bool     `json:"hot"`
		Video                bool     `json:"video"`
		Grad                 string   `json:"grad"`
		Emoji                string   `json:"emoji"`
		Amenities            []string `json:"amenities"`
		LandlordName         string   `json:"landlord_name"`
		LandlordVerified     bool     `json:"landlord_verified"`
		LandlordResponseRate int      `json:"landlord_response_rate"`
	}{
		UtilitiesMonthly: 45, Grad: "from-coral to-sunshine", Emoji: "🏠",
		LandlordName: "Sandra", LandlordVerified: true, LandlordResponseRate: 95,
	}
	if err := bindJSON(r, &p); err != nil {
		return err
	}
	created, err := store.CreateListing(r.Context(), s.DB.Executor, &model.Listing{
		Title: p.Title, Type: p.Type, PricePer: p.PricePer, Total: p.Total, UtilitiesMonthly: p.UtilitiesMonthly,
		Deposit: p.Deposit, Walk: p.Walk, Latitude: p.Latitude, Longitude: p.Longitude, Rating: p.Rating,
		Reviews: p.Reviews, Verified: p.Verified, Hot: p.Hot, Video: p.Video, Grad: p.Grad, Emoji: p.Emoji,
		Amenities: p.Amenities, LandlordName: p.LandlordName, LandlordVerified: p.LandlordVerified,
		LandlordResponseRate: p.LandlordResponseRate,
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, created)
	return nil
}

func (s *Server) uploadListingPhoto(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	id, err := pathInt(r, "listing_id")
	if err != nil {
		return err
	}
	up, err := parseUpload(w, r)
	if err != nil {
		return err
	}
	defer up.close()

	ctx, ex := r.Context(), s.DB.Executor
	listing, err := store.ListingByID(ctx, ex, id)
	if err != nil {
		return err
	}
	if listing == nil {
		return httpErr(http.StatusNotFound, "Listing not found")
	}
	if err := ownsListing(user, listing); err != nil {
		return err
	}
	if !can(user, PermListings) && len(listing.Photos) >= maxListingPhotos {
		return httpErr(http.StatusUnprocessableEntity, "A listing can have at most "+itoa(maxListingPhotos)+" photos")
	}
	uploaded, err := s.uploadImage(ctx, up, "cribby/listings/"+itoa(id), storage.TransformListing)
	if err != nil {
		return err
	}
	photos := append(db.JSONList[model.Photo]{}, listing.Photos...)
	photoID := security.NewUUID()
	photos = append(photos, model.Photo{
		ID: photoID, URL: uploaded.URL, PublicID: uploaded.PublicID,
		Alt: r.FormValue("alt"), UploadedAt: db.Time{Time: time.Now().UTC()},
	})
	if err := store.SetListingPhotos(ctx, ex, id, photos); err != nil {
		return err
	}
	if err := s.repend(ctx, user, listing); err != nil {
		return err
	}
	s.checkPhotoCopy(ctx, user, listing, photoID, up)
	return s.respondListing(w, r, id)
}

func (s *Server) deleteListingPhoto(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	id, err := pathInt(r, "listing_id")
	if err != nil {
		return err
	}
	photoID := r.PathValue("photo_id")
	ctx, ex := r.Context(), s.DB.Executor
	listing, err := store.ListingByID(ctx, ex, id)
	if err != nil {
		return err
	}
	if listing == nil {
		return httpErr(http.StatusNotFound, "Listing not found")
	}
	if err := ownsListing(user, listing); err != nil {
		return err
	}
	var match *model.Photo
	kept := db.JSONList[model.Photo]{}
	for i := range listing.Photos {
		if listing.Photos[i].ID == photoID {
			match = &listing.Photos[i]
		} else {
			kept = append(kept, listing.Photos[i])
		}
	}
	if match == nil {
		return httpErr(http.StatusNotFound, "Photo not found")
	}
	if s.photos.Configured() {
		if err := s.photos.Destroy(ctx, match.PublicID); err != nil {
			s.log.Error("deleting listing photo", "err", err)
			return httpErr(http.StatusBadGateway, "Couldn't delete photo from storage — try again")
		}
	}
	if err := store.SetListingPhotos(ctx, ex, id, kept); err != nil {
		return err
	}
	if err := store.DeletePhotoHash(ctx, ex, photoID); err != nil {
		s.log.Warn("deleting photo fingerprint", "err", err)
	}
	return s.respondListing(w, r, id)
}

func (s *Server) respondListing(w http.ResponseWriter, r *http.Request, id int) error {
	l, err := store.ListingByID(r.Context(), s.DB.Executor, id)
	if err != nil {
		return err
	}
	if err := s.attachChecklist(r, l); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, l)
	return nil
}

// uploadListingVideo attaches (or replaces) the listing's single walkthrough video.
func (s *Server) uploadListingVideo(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	id, err := pathInt(r, "listing_id")
	if err != nil {
		return err
	}
	ctx, ex := r.Context(), s.DB.Executor
	listing, err := store.ListingByID(ctx, ex, id)
	if err != nil {
		return err
	}
	if listing == nil {
		return httpErr(http.StatusNotFound, "Listing not found")
	}
	if err := ownsListing(user, listing); err != nil {
		return err
	}
	if !s.photos.Configured() {
		return httpErr(http.StatusServiceUnavailable, "Photo storage is not configured on this environment")
	}
	up, err := parseUploadLimit(w, r, maxVideoRequest, "Video must be under 50MB")
	if err != nil {
		return err
	}
	defer up.close()
	data, err := up.readVideo()
	if err != nil {
		return err
	}
	uploaded, err := s.photos.UploadVideo(ctx, data, "cribby/listings/"+itoa(id)+"/video")
	if err != nil {
		s.log.Error("video upload failed", "err", err)
		return httpErr(http.StatusBadGateway, "Couldn't upload the video — try again")
	}
	// Length is only known once Cloudinary has read the file, so a too-long video is uploaded and
	// then immediately deleted. The half-second of slack covers rounding (a "1:00" clip is 60.0x s).
	if uploaded.DurationSec > maxVideoSeconds+0.5 {
		if err := s.photos.DestroyVideo(ctx, uploaded.PublicID); err != nil {
			s.log.Warn("deleting over-length listing video", "err", err)
		}
		return httpErr(http.StatusBadRequest, "Video must be 1 minute or shorter")
	}
	if err := store.SetListingVideo(ctx, ex, id, &uploaded.URL, &uploaded.PublicID); err != nil {
		return err
	}
	// The previous video is now orphaned; failing to delete it must not fail the request.
	if listing.VideoPublicID != nil {
		if err := s.photos.DestroyVideo(ctx, *listing.VideoPublicID); err != nil {
			s.log.Warn("deleting replaced listing video", "err", err)
		}
	}
	if err := s.repend(ctx, user, listing); err != nil {
		return err
	}
	return s.respondListing(w, r, id)
}

func (s *Server) deleteListingVideo(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	id, err := pathInt(r, "listing_id")
	if err != nil {
		return err
	}
	ctx, ex := r.Context(), s.DB.Executor
	listing, err := store.ListingByID(ctx, ex, id)
	if err != nil {
		return err
	}
	if listing == nil {
		return httpErr(http.StatusNotFound, "Listing not found")
	}
	if err := ownsListing(user, listing); err != nil {
		return err
	}
	if listing.VideoURL == nil {
		return httpErr(http.StatusNotFound, "This listing has no video")
	}
	if listing.VideoPublicID != nil && s.photos.Configured() {
		if err := s.photos.DestroyVideo(ctx, *listing.VideoPublicID); err != nil {
			s.log.Error("deleting listing video", "err", err)
			return httpErr(http.StatusBadGateway, "Couldn't delete the video from storage — try again")
		}
	}
	if err := store.SetListingVideo(ctx, ex, id, nil, nil); err != nil {
		return err
	}
	return s.respondListing(w, r, id)
}
