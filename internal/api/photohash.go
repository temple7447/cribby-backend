package api

import (
	"bytes"
	"context"
	"image"
	_ "image/jpeg" // decoders used by image.Decode
	_ "image/png"
	"io"

	"campus-backend/internal/model"
	"campus-backend/internal/store"
)

const maxHashPixels = 50_000_000 // refuse to unpack absurdly large pictures just to fingerprint them

// photoHash is a 64-bit "difference hash": it shrinks the picture to 9x8 greys and records whether each one is
// darker than its neighbour. Resizing or re-compressing a photo (as WhatsApp does) barely changes it. ok is
// false when the picture can't be read here (WebP, HEIC) or has too little detail to tell apart from others.
func photoHash(data []byte) (hash uint64, ok bool) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 9 || cfg.Height < 8 || cfg.Width > maxHashPixels/cfg.Height {
		return 0, false
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return 0, false
	}
	b := img.Bounds()
	const samples = 8 // per cell side, spread evenly: plenty for an average and cheap on big photos
	var grey [8][9]uint64
	for y := range 8 {
		for x := range 9 {
			for sy := range samples {
				for sx := range samples {
					px := b.Min.X + (x*samples+sx)*b.Dx()/(9*samples)
					py := b.Min.Y + (y*samples+sy)*b.Dy()/(8*samples)
					r, g, bl, _ := img.At(px, py).RGBA()
					grey[y][x] += (299*uint64(r) + 587*uint64(g) + 114*uint64(bl)) / 1000
				}
			}
		}
	}
	ones := 0
	for y := range 8 {
		for x := range 8 {
			hash <<= 1
			if grey[y][x] < grey[y][x+1] {
				hash |= 1
				ones++
			}
		}
	}
	return hash, ones >= 8 && ones <= 56
}

// checkPhotoCopy remembers a new photo's fingerprint. If the same picture is already on a home someone else
// posted, this home is flagged as a possible copy and held for an admin. Problems here never fail the upload.
func (s *Server) checkPhotoCopy(ctx context.Context, user *model.User, l *model.Listing, photoID string, up *upload) {
	if _, err := up.file.Seek(0, io.SeekStart); err != nil {
		return
	}
	data, err := io.ReadAll(io.LimitReader(up.file, maxUploadBytes))
	if err != nil {
		return
	}
	hash, ok := photoHash(data)
	if !ok {
		return
	}
	ex := s.DB.Executor
	warn := func(err error) { s.log.Warn("photo copy check", "listing", l.ID, "err", err) }
	dup := 0
	if l.OwnerID != nil { // homes the Cribby team added are the originals
		if dup, err = store.FindPhotoOfOtherOwner(ctx, ex, hash, *l.OwnerID, l.ID); err != nil {
			warn(err)
			return
		}
	}
	if err := store.SavePhotoHash(ctx, ex, photoID, l.ID, hash); err != nil {
		warn(err)
	}
	if dup == 0 {
		return
	}
	flags, err := store.DuplicateFlags(ctx, ex, []int{l.ID})
	if err != nil {
		warn(err)
		return
	}
	if len(flags) == 0 {
		if err := store.FlagDuplicate(ctx, ex, l.ID, dup); err != nil {
			warn(err)
			return
		}
	}
	if l.Status == model.ListingApproved && !can(user, PermListings) {
		if err := store.SetListingStatus(ctx, ex, l.ID, model.ListingPending, nil); err != nil {
			warn(err)
		}
	}
}
