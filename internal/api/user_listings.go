package api

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"campus-backend/internal/country"
	"campus-backend/internal/db"
	"campus-backend/internal/geo"
	"campus-backend/internal/model"
	"campus-backend/internal/store"
)

// Students and landlords can post their own apartments. A post starts "pending" and only
// becomes public once an admin approves it — so fake or scam listings never go live
// unreviewed. Editing it (text, price, location or photos) sends it back for review.

const (
	maxListingPhotos   = 10
	maxPostsPerDay     = 5
	maxNewPosterPerDay = 2 // until someone has a listing an admin approved, or a verified ID
	walkSpeedKMH       = 5.0
	walkDetourFactor   = 1.3 // streets aren't straight lines
	maxDescriptionLen  = 2000
	maxReviewNoteLen   = 500
	minTitleLen        = 4
	maxTitleLen        = 120
	maxAddressLen      = 300
	maxListingTypeLen  = 40
	maxListingAmenity  = 40
	maxListingAmenitys = 20
	maxRoomCount       = 20
	maxCapacity        = 30
)

// listingInput is what a user can set on their own listing.
type listingInput struct {
	Title            string   `json:"title"`
	Type             string   `json:"type"`
	PricePer         int      `json:"price_per"`
	RentPeriod       string   `json:"rent_period"` // what price_per and total cover: "month" (default) or "year"
	Total            *int     `json:"total"`
	UtilitiesMonthly int      `json:"utilities_monthly"`
	Deposit          int      `json:"deposit"`
	Latitude         *float64 `json:"latitude"`
	Longitude        *float64 `json:"longitude"`
	Address          string   `json:"address"`
	Description      string   `json:"description"`
	Amenities        []string `json:"amenities"`
	Country          string   `json:"country"`        // ISO code; defaults to the poster's country
	AvailableFrom    string   `json:"available_from"` // YYYY-MM-DD, "" = available now
	Bedrooms         int      `json:"bedrooms"`
	Bathrooms        int      `json:"bathrooms"`
	Capacity         int      `json:"capacity"` // how many people it fits
	Gender           string   `json:"gender"`   // "" or "any" (anyone) | male | female

	// Owner and admin only, for homes they post on a landlord's behalf; ignored from everyone else.
	LandlordName string `json:"landlord_name"`
	SchoolID     *int   `json:"school_id"` // the school the walking time is measured to
}

func (in *listingInput) clean() error {
	in.Title = strings.TrimSpace(in.Title)
	in.Type = strings.TrimSpace(in.Type)
	in.Address = strings.TrimSpace(in.Address)
	in.Description = strings.TrimSpace(in.Description)
	switch n := utf8.RuneCountInString(in.Title); {
	case n < minTitleLen:
		return httpErr(http.StatusUnprocessableEntity, "Give your listing a title (at least 4 characters)")
	case n > maxTitleLen:
		return httpErr(http.StatusUnprocessableEntity, "Title is too long (120 characters max)")
	}
	if in.Type == "" || utf8.RuneCountInString(in.Type) > maxListingTypeLen {
		return httpErr(http.StatusUnprocessableEntity, "Choose the type of place")
	}
	if in.PricePer <= 0 || in.PricePer > 100_000_000 {
		return httpErr(http.StatusUnprocessableEntity, "Enter the rent per person")
	}
	if in.Total != nil && (*in.Total < in.PricePer || *in.Total > 1_000_000_000) {
		return httpErr(http.StatusUnprocessableEntity, "Total rent can't be less than the rent per person")
	}
	if in.Deposit < 0 || in.UtilitiesMonthly < 0 {
		return httpErr(http.StatusUnprocessableEntity, "Deposit and utilities can't be negative")
	}
	if in.Latitude == nil || in.Longitude == nil || math.IsNaN(*in.Latitude) || math.IsNaN(*in.Longitude) ||
		*in.Latitude < -90 || *in.Latitude > 90 || *in.Longitude < -180 || *in.Longitude > 180 {
		return httpErr(http.StatusUnprocessableEntity, "Pin the apartment's location on the map")
	}
	if utf8.RuneCountInString(in.Address) > maxAddressLen {
		return httpErr(http.StatusUnprocessableEntity, "Address is too long")
	}
	if utf8.RuneCountInString(in.Description) > maxDescriptionLen {
		return httpErr(http.StatusUnprocessableEntity, "Description is too long (2000 characters max)")
	}
	amenities := make([]string, 0, len(in.Amenities))
	for _, a := range in.Amenities {
		if a = strings.TrimSpace(a); a != "" && utf8.RuneCountInString(a) <= maxListingAmenity {
			amenities = append(amenities, a)
		}
	}
	if len(amenities) > maxListingAmenitys {
		amenities = amenities[:maxListingAmenitys]
	}
	in.Amenities = amenities
	in.AvailableFrom = strings.TrimSpace(in.AvailableFrom)
	if in.AvailableFrom != "" {
		d, err := time.Parse("2006-01-02", in.AvailableFrom)
		if err != nil {
			return httpErr(http.StatusUnprocessableEntity, "Enter the available-from date as year-month-day")
		}
		if d.After(time.Now().UTC().AddDate(2, 0, 0)) {
			return httpErr(http.StatusUnprocessableEntity, "The available-from date is too far away")
		}
	}
	if in.Bedrooms < 0 || in.Bedrooms > maxRoomCount || in.Bathrooms < 0 || in.Bathrooms > maxRoomCount {
		return httpErr(http.StatusUnprocessableEntity, "Bedrooms and bathrooms must be between 0 and 20")
	}
	if in.Capacity < 0 || in.Capacity > maxCapacity {
		return httpErr(http.StatusUnprocessableEntity, "How many people it fits must be between 0 and 30")
	}
	switch rp := strings.ToLower(strings.TrimSpace(in.RentPeriod)); rp {
	case "":
		in.RentPeriod = ""
	case model.RentMonth, model.RentYear:
		in.RentPeriod = rp
	default:
		return httpErr(http.StatusUnprocessableEntity, "Choose whether the rent is per month or per year")
	}
	switch g := strings.ToLower(strings.TrimSpace(in.Gender)); g {
	case "", "any":
		in.Gender = ""
	case "male", "female":
		in.Gender = g
	default:
		return httpErr(http.StatusUnprocessableEntity, "Choose anyone, male or female for who the home suits")
	}
	return nil
}

// walkMinutes estimates the walk from the poster's school, or 0 when we don't know it.
func (s *Server) walkMinutes(ctx context.Context, user *model.User, lat, lng float64) int {
	slat, slng, err := s.schoolOrigin(ctx, user.SchoolID)
	if err != nil || slat == nil || slng == nil {
		return 0
	}
	km := geo.HaversineKM(*slat, *slng, lat, lng) * walkDetourFactor
	return int(math.Min(999, math.Ceil(km/walkSpeedKMH*60)))
}

// publicName is what other people see for this user: the display name when they have one,
// otherwise their name (accounts made in the app have no display name yet).
func publicName(u *model.User) string {
	if u.DisplayName != "" {
		return u.DisplayName
	}
	return u.Name
}

func (s *Server) postUserListing(w http.ResponseWriter, r *http.Request, user *model.User) error {
	var in listingInput
	if err := bindJSON(r, &in); err != nil {
		return err
	}
	if err := in.clean(); err != nil {
		return err
	}
	ctx, ex := r.Context(), s.DB.Executor
	n, err := store.CountRecentByOwner(ctx, ex, user.ID, db.Time{Time: time.Now().UTC().Add(-24 * time.Hour)})
	if err != nil {
		return err
	}
	if n >= maxPostsPerDay && !can(user, PermOnboard) {
		return httpErr(http.StatusTooManyRequests, "You've posted a lot today — please try again tomorrow")
	}
	total := in.PricePer
	if in.Total != nil {
		total = *in.Total
	}
	owner := user.ID
	verified, err := store.IsLandlordVerified(ctx, ex, user.ID)
	if err != nil {
		return err
	}
	if !verified && !can(user, PermListings) && n >= maxNewPosterPerDay {
		approved, err := store.CountApprovedByOwner(ctx, ex, user.ID)
		if err != nil {
			return err
		}
		if approved == 0 {
			return httpErr(http.StatusTooManyRequests, "New posters can add 2 homes a day. Get verified, or wait for your first home to be approved, to post more")
		}
	}
	landlord, walker := publicName(user), *user
	if can(user, PermOnboard) {
		if name := clipText(in.LandlordName, 80); name != "" {
			landlord = name
		}
		if in.SchoolID != nil {
			walker.SchoolID = in.SchoolID
		}
	}
	// The same home posted twice: yours is blocked, someone else's is held for an admin to compare.
	dupID, dupOwner, err := store.FindDuplicateListing(ctx, ex, in.Address, *in.Latitude, *in.Longitude, in.PricePer)
	if err != nil {
		return err
	}
	if dupID != 0 && dupOwner == user.ID {
		return httpErr(http.StatusConflict, "You've already posted this home. Edit that listing instead.")
	}
	// Verified landlords and admins go live straight away; everyone else waits for review.
	status := model.ListingPending
	if dupID == 0 && (verified || can(user, PermListings)) {
		status = model.ListingApproved
	}
	created, err := store.CreateListing(ctx, ex, &model.Listing{
		Title: in.Title, Type: in.Type, PricePer: in.PricePer, RentPeriod: in.RentPeriod, Total: total, UtilitiesMonthly: in.UtilitiesMonthly,
		Deposit: in.Deposit, Walk: s.walkMinutes(ctx, &walker, *in.Latitude, *in.Longitude),
		Latitude: in.Latitude, Longitude: in.Longitude, Grad: "from-coral to-sunshine", Emoji: "🏠",
		Amenities: in.Amenities, LandlordName: landlord, LandlordVerified: verified, OwnerID: &owner, Status: status,
		Description: in.Description, Address: in.Address, Country: listingCountry(in.Country, user.Country),
		AvailableFrom: in.AvailableFrom, Bedrooms: in.Bedrooms, Bathrooms: in.Bathrooms, Capacity: in.Capacity, Gender: in.Gender,
	})
	if err != nil {
		return err
	}
	if dupID != 0 {
		if err := store.FlagDuplicate(ctx, ex, created.ID, dupID); err != nil {
			s.log.Warn("could not flag duplicate", "err", err)
		}
	}
	writeJSON(w, http.StatusCreated, created)
	return nil
}

// listMyListings: everything the signed-in user has posted, with its review status.
func (s *Server) listMyListings(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	out, err := store.ListingsByOwner(r.Context(), s.DB.Executor, user.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// updateListing: the owner (or an admin) edits a listing. A non-admin edit goes back
// into the review queue.
func (s *Server) updateListing(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	l, err := s.listingForOwner(r, user)
	if err != nil {
		return err
	}
	if l.Status == model.ListingRemoved {
		return httpErr(http.StatusConflict, "This listing was taken down — post it again instead")
	}
	var in listingInput
	if err := bindJSON(r, &in); err != nil {
		return err
	}
	if err := in.clean(); err != nil {
		return err
	}
	moved := l.Address != in.Address || l.Latitude == nil || l.Longitude == nil || *l.Latitude != *in.Latitude || *l.Longitude != *in.Longitude
	if moved && !can(user, PermListings) && l.Verified {
		if err := store.SetListingVerified(r.Context(), s.DB.Executor, l.ID, false); err != nil {
			return err
		}
		l.Verified = false // it must be checked again at the new place
	}
	l.Title, l.Type, l.PricePer, l.UtilitiesMonthly, l.Deposit = in.Title, in.Type, in.PricePer, in.UtilitiesMonthly, in.Deposit
	if in.RentPeriod != "" { // an older app that doesn't send it keeps the period the home already has
		l.RentPeriod = in.RentPeriod
	}
	l.Total = in.PricePer
	if in.Total != nil {
		l.Total = *in.Total
	}
	l.Latitude, l.Longitude, l.Address, l.Description, l.Amenities = in.Latitude, in.Longitude, in.Address, in.Description, in.Amenities
	l.Walk = s.walkMinutes(r.Context(), user, *in.Latitude, *in.Longitude)
	l.AvailableFrom, l.Bedrooms, l.Bathrooms, l.Capacity, l.Gender = in.AvailableFrom, in.Bedrooms, in.Bathrooms, in.Capacity, in.Gender
	if !can(user, PermListings) {
		stay, err := s.staysLive(r.Context(), user, l)
		if err != nil {
			return err
		}
		if !stay {
			l.Status, l.ReviewNote = model.ListingPending, nil
		}
	}
	if err := store.UpdateListingDetails(r.Context(), s.DB.Executor, l); err != nil {
		return err
	}
	return s.respondListing(w, r, l.ID)
}

// deleteListing: the owner takes their listing down (e.g. it's been rented). It's kept
// (bookings and chats may point at it) but never shown publicly again.
func (s *Server) deleteListing(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	l, err := s.listingForOwner(r, user)
	if err != nil {
		return err
	}
	if err := store.SetListingStatus(r.Context(), s.DB.Executor, l.ID, model.ListingRemoved, nil); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- admin review ----

func (s *Server) adminListListings(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	status := newQuery(r).str("status")
	if status == "" {
		status = model.ListingPending
	}
	switch status {
	case model.ListingPending, model.ListingApproved, model.ListingRejected, model.ListingRemoved:
	default:
		return httpErr(http.StatusUnprocessableEntity, "Unknown status")
	}
	out, err := store.ListingsByStatus(r.Context(), s.DB.Executor, status)
	if err != nil {
		return err
	}
	ids := make([]int, len(out))
	for i := range out {
		ids[i] = out[i].ID
	}
	flags, err := store.DuplicateFlags(r.Context(), s.DB.Executor, ids)
	if err != nil {
		return err
	}
	type adminListing struct {
		model.Listing
		DuplicateOf *int `json:"duplicate_of"`
	}
	res := make([]adminListing, len(out))
	for i, l := range out {
		res[i] = adminListing{Listing: l}
		if d, ok := flags[l.ID]; ok {
			res[i].DuplicateOf = &d
		}
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

func (s *Server) adminReviewListing(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	id, err := pathInt(r, "listing_id")
	if err != nil {
		return err
	}
	p := struct {
		Decision string `json:"decision" validate:"required,oneof=approve|reject"`
		Note     string `json:"note"`
	}{}
	if err := bindJSON(r, &p); err != nil {
		return err
	}
	ctx, ex := r.Context(), s.DB.Executor
	l, err := store.ListingByID(ctx, ex, id)
	if err != nil {
		return err
	}
	if l == nil {
		return httpErr(http.StatusNotFound, "Listing not found")
	}
	note := strings.TrimSpace(p.Note)
	if utf8.RuneCountInString(note) > maxReviewNoteLen {
		return httpErr(http.StatusUnprocessableEntity, "Note is too long (500 characters max)")
	}
	status, notePtr := model.ListingApproved, (*string)(nil)
	if p.Decision == "reject" {
		if note == "" {
			return httpErr(http.StatusUnprocessableEntity, "Tell the poster why it was rejected")
		}
		status, notePtr = model.ListingRejected, &note
	}
	if err := store.SetListingStatus(ctx, ex, id, status, notePtr); err != nil {
		return err
	}
	if l.OwnerID != nil {
		if status == model.ListingApproved {
			msg := l.Title + " was approved and students can now see it."
			if amt, err := store.GetUserListingReward(ctx, ex); err == nil && amt > 0 && !l.Verified {
				msg += " Once someone from Cribby has visited and verified it, you earn your reward."
			}
			s.notify("", *l.OwnerID, "Your home is live 🎉", msg, fmt.Sprintf("/listing/%d", id))
			// The poster's reward is paid when the home is verified in person (see setListingVerified), not on approval.
			if l.Verified {
				s.creditUserListingReward(ctx, id, *l.OwnerID, l.Title)
			}
		} else {
			s.notify("", *l.OwnerID, "Your home needs changes", note, "/my-listings")
		}
	}
	return s.respondListing(w, r, id)
}

// ---- ownership helpers ----

// ownsListing: admins may manage any listing; anyone else only their own.
func ownsListing(user *model.User, l *model.Listing) error {
	if can(user, PermListings) || (l.OwnerID != nil && *l.OwnerID == user.ID) {
		return nil
	}
	return httpErr(http.StatusForbidden, "You can only change your own listings")
}

func (s *Server) listingForOwner(r *http.Request, user *model.User) (*model.Listing, error) {
	id, err := pathInt(r, "listing_id")
	if err != nil {
		return nil, err
	}
	l, err := store.ListingByID(r.Context(), s.DB.Executor, id)
	if err != nil {
		return nil, err
	}
	if l == nil {
		return nil, httpErr(http.StatusNotFound, "Listing not found")
	}
	return l, ownsListing(user, l)
}

// canManageListing reports whether the (optional) caller is the owner or an admin —
// they may see a listing that isn't public yet.
func (s *Server) canManageListing(r *http.Request, l *model.Listing) bool {
	if strings.TrimSpace(r.Header.Get("Authorization")) == "" {
		return false
	}
	user, err := s.currentUser(r)
	return err == nil && ownsListing(user, l) == nil
}

// repend sends an owner-changed listing back for review (admins' changes stand).
func (s *Server) repend(ctx context.Context, user *model.User, l *model.Listing) error {
	if can(user, PermListings) || l.Status == model.ListingPending || l.Status == model.ListingRemoved {
		return nil
	}
	if stay, err := s.staysLive(ctx, user, l); err != nil || stay {
		return err
	}
	return store.SetListingStatus(ctx, s.DB.Executor, l.ID, model.ListingPending, nil)
}

// staysLive: a verified landlord's edit to an already-live listing doesn't send it back for review.
func (s *Server) staysLive(ctx context.Context, user *model.User, l *model.Listing) (bool, error) {
	if l.Status != model.ListingApproved {
		return false, nil
	}
	return store.IsLandlordVerified(ctx, s.DB.Executor, user.ID)
}

// setListingVerified: PATCH /listings/{id}/verified {"verified": true|false}.
func (s *Server) setListingVerified(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	id, err := pathInt(r, "listing_id")
	if err != nil {
		return err
	}
	p := struct {
		Verified bool `json:"verified"`
	}{}
	if err := bindJSON(r, &p); err != nil {
		return err
	}
	ctx, ex := r.Context(), s.DB.Executor
	l, err := store.ListingByID(ctx, ex, id)
	if err != nil {
		return err
	}
	if l == nil {
		return httpErr(http.StatusNotFound, "Listing not found")
	}
	// Staff and verifiers can check any home; an active agent can check homes in the school areas they cover.
	ok, err := s.canVerify(r, user)
	if err == nil && !ok {
		ok, err = store.AgentCoversHome(ctx, ex, user.ID, l)
	}
	if err != nil {
		return err
	}
	if !ok {
		return httpErr(http.StatusForbidden, "Only verifiers, or the agent for this home's area, can do this")
	}
	if l.OwnerID != nil && *l.OwnerID == user.ID {
		return httpErr(http.StatusForbidden, "You can't verify your own listing")
	}
	if err := store.SetListingVerified(ctx, ex, id, p.Verified); err != nil {
		return err
	}
	if p.Verified && !l.Verified { // count it for the verifier's track record (admins aren't tracked)
		if err := store.CreditVerifier(ctx, ex, user.ID, l.ID); err != nil {
			s.log.Warn("could not credit verifier", "err", err)
		}
		// Pay the poster for a home that was checked in person. Once per home, and only for a live one, so
		// a home can't earn its poster money before an admin has approved it.
		if l.OwnerID != nil && l.Status == model.ListingApproved {
			s.creditUserListingReward(ctx, id, *l.OwnerID, l.Title)
		}
		// And pay the agent who made the visit (only if they are the area's agent; see rewardAgentVisit).
		s.rewardAgentVisit(ctx, user.ID, l)
	}
	return s.respondListing(w, r, id)
}

// adminBoostListing: PUT /admin/listings/{id}/boost {"days": 30} makes it a featured spot (ranks first) for that
// long. 0 ends it. The fee is collected outside the app for now; this just records the spot.
func (s *Server) adminBoostListing(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	id, err := pathInt(r, "listing_id")
	if err != nil {
		return err
	}
	p := struct {
		Days int `json:"days"`
	}{}
	if err := bindJSON(r, &p); err != nil {
		return err
	}
	if p.Days < 0 || p.Days > 365 {
		return httpErr(http.StatusUnprocessableEntity, "Days must be 0 to 365")
	}
	ctx, ex := r.Context(), s.DB.Executor
	l, err := store.ListingByID(ctx, ex, id)
	if err != nil {
		return err
	}
	if l == nil {
		return httpErr(http.StatusNotFound, "Listing not found")
	}
	var until *db.Time
	if p.Days > 0 {
		t := db.Time{Time: time.Now().UTC().Add(time.Duration(p.Days) * 24 * time.Hour)}
		until = &t
	}
	if err := store.SetListingBoost(ctx, ex, id, until); err != nil {
		return err
	}
	return s.respondListing(w, r, id)
}

// listingCountry is the country a new home is in: the one the poster chose, else their own.
func listingCountry(chosen, fallback string) string {
	if country.Valid(chosen) {
		return country.Normalize(chosen)
	}
	return country.Normalize(fallback)
}

// adminAllListings: GET /admin/listings/all — every home in every status, including ones hidden after a
// report, which the public list leaves out (so staff see the whole picture in one place).
func (s *Server) adminAllListings(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	listings, err := store.SearchListings(r.Context(), s.DB.Executor, store.ListingSearch{IncludeHidden: true})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, listings)
	return nil
}

// adminSetListingHidden: PATCH /admin/listings/{listing_id}/hidden — hide a home from students, or show it again.
func (s *Server) adminSetListingHidden(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	id, err := pathInt(r, "listing_id")
	if err != nil {
		return err
	}
	var p struct {
		Hidden bool `json:"hidden"`
	}
	if err := bindJSON(r, &p); err != nil {
		return err
	}
	ctx, ex := r.Context(), s.DB.Executor
	l, err := store.ListingByID(ctx, ex, id)
	if err != nil {
		return err
	}
	if l == nil {
		return httpErr(http.StatusNotFound, "Listing not found")
	}
	if err := store.SetListingHidden(ctx, ex, id, p.Hidden); err != nil {
		return err
	}
	return s.respondListing(w, r, id)
}

// listingForOwnerOrAreaAgent is listingForOwner, and also lets an active agent who covers the home's school
// area fill in its visit checklist (they are the person who went there).
func (s *Server) listingForOwnerOrAreaAgent(r *http.Request, user *model.User) (*model.Listing, error) {
	id, err := pathInt(r, "listing_id")
	if err != nil {
		return nil, err
	}
	ctx, ex := r.Context(), s.DB.Executor
	l, err := store.ListingByID(ctx, ex, id)
	if err != nil {
		return nil, err
	}
	if l == nil {
		return nil, httpErr(http.StatusNotFound, "Listing not found")
	}
	if ownsListing(user, l) == nil {
		return l, nil
	}
	if covers, err := store.AgentCoversHome(ctx, ex, user.ID, l); err != nil {
		return nil, err
	} else if covers {
		return l, nil
	}
	return nil, httpErr(http.StatusForbidden, "You can only change your own listings")
}
