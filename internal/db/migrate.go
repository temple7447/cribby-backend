package db

import (
	"context"
	"fmt"
	"strings"
)

// The migration chain below mirrors alembic/versions/*.py one-for-one and
// records progress in the same alembic_version table. A database already
// managed by Alembic (SQLite file or Neon) is therefore recognised as up to
// date, and a fresh one ends up identical — so Alembic and this binary stay
// interchangeable during the cutover.

type migration struct {
	rev   string
	stmts []string
}

// Placeholders: {PK} auto-increment primary key, {TS} timestamp with tz.
var migrations = []migration{
	{"f412bf25ed50", []string{ // initial schema
		`CREATE TABLE listings (
			id {PK}, title VARCHAR(200) NOT NULL, type VARCHAR(50) NOT NULL,
			price_per INTEGER NOT NULL, total INTEGER NOT NULL, utilities_monthly INTEGER NOT NULL,
			deposit INTEGER NOT NULL, walk INTEGER NOT NULL, rating FLOAT NOT NULL, reviews INTEGER NOT NULL,
			verified BOOLEAN NOT NULL, hot BOOLEAN NOT NULL, video BOOLEAN NOT NULL,
			grad VARCHAR(50) NOT NULL, emoji VARCHAR(8) NOT NULL, amenities JSON NOT NULL,
			landlord_name VARCHAR(100) NOT NULL, landlord_verified BOOLEAN NOT NULL,
			landlord_response_rate INTEGER NOT NULL,
			created_at {TS} DEFAULT (CURRENT_TIMESTAMP) NOT NULL)`,
		`CREATE TABLE users (
			id {PK}, email VARCHAR(255) NOT NULL, hashed_password VARCHAR(255) NOT NULL,
			name VARCHAR(100) NOT NULL, school VARCHAR(150) NOT NULL, avatar_emoji VARCHAR(8) NOT NULL,
			verification_status VARCHAR(20) NOT NULL,
			created_at {TS} DEFAULT (CURRENT_TIMESTAMP) NOT NULL)`,
		`CREATE UNIQUE INDEX ix_users_email ON users (email)`,
		`CREATE TABLE bookings (
			id {PK}, user_id INTEGER NOT NULL REFERENCES users (id), listing_id INTEGER NOT NULL REFERENCES listings (id),
			move_in_date DATE NOT NULL, lease_months INTEGER NOT NULL, status VARCHAR(20) NOT NULL,
			guarantor_name VARCHAR(100), guarantor_email VARCHAR(255), guarantor_status VARCHAR(20) NOT NULL,
			message_to_landlord TEXT, request_sent BOOLEAN NOT NULL, landlord_approved BOOLEAN NOT NULL,
			guarantor_signed BOOLEAN NOT NULL, lease_signed BOOLEAN NOT NULL, deposit_paid BOOLEAN NOT NULL,
			keys_collected BOOLEAN NOT NULL,
			created_at {TS} DEFAULT (CURRENT_TIMESTAMP) NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS ix_bookings_listing_id ON bookings (listing_id)`,
		`CREATE INDEX ix_bookings_user_id ON bookings (user_id)`,
		`CREATE TABLE favorites (
			id {PK}, user_id INTEGER NOT NULL REFERENCES users (id), listing_id INTEGER NOT NULL REFERENCES listings (id),
			created_at {TS} DEFAULT (CURRENT_TIMESTAMP) NOT NULL,
			CONSTRAINT uq_favorite_user_listing UNIQUE (user_id, listing_id))`,
		`CREATE INDEX ix_favorites_listing_id ON favorites (listing_id)`,
		`CREATE INDEX ix_favorites_user_id ON favorites (user_id)`,
		`CREATE TABLE roommate_profiles (
			id {PK}, user_id INTEGER NOT NULL REFERENCES users (id), name VARCHAR(100) NOT NULL,
			age INTEGER NOT NULL, school VARCHAR(150) NOT NULL, year VARCHAR(30) NOT NULL,
			budget_min INTEGER NOT NULL, budget_max INTEGER NOT NULL, move_in_date VARCHAR(30) NOT NULL,
			tags JSON NOT NULL, bio TEXT NOT NULL, looking_for TEXT NOT NULL, preferred_areas JSON NOT NULL,
			verified BOOLEAN NOT NULL, visibility VARCHAR(20) NOT NULL, emoji VARCHAR(8) NOT NULL,
			grad VARCHAR(50) NOT NULL,
			created_at {TS} DEFAULT (CURRENT_TIMESTAMP) NOT NULL)`,
		`CREATE UNIQUE INDEX ix_roommate_profiles_user_id ON roommate_profiles (user_id)`,
		`CREATE TABLE conversations (
			id {PK}, user_id INTEGER NOT NULL REFERENCES users (id), kind VARCHAR(20) NOT NULL,
			listing_id INTEGER REFERENCES listings (id), roommate_profile_id INTEGER REFERENCES roommate_profiles (id),
			title VARCHAR(150) NOT NULL, subtitle VARCHAR(200) NOT NULL, emoji VARCHAR(8) NOT NULL,
			grad VARCHAR(50) NOT NULL,
			created_at {TS} DEFAULT (CURRENT_TIMESTAMP) NOT NULL)`,
		`CREATE INDEX ix_conversations_user_id ON conversations (user_id)`,
		`CREATE TABLE messages (
			id {PK}, conversation_id INTEGER NOT NULL REFERENCES conversations (id), sender VARCHAR(10) NOT NULL,
			text TEXT NOT NULL, read BOOLEAN NOT NULL,
			created_at {TS} DEFAULT (CURRENT_TIMESTAMP) NOT NULL)`,
		`CREATE INDEX ix_messages_conversation_id ON messages (conversation_id)`,
	}},
	{"d383b8895691", []string{ // verification codes, admin flag, reports, blocks
		`CREATE TABLE blocks (
			id {PK}, blocker_id INTEGER NOT NULL REFERENCES users (id), blocked_id INTEGER NOT NULL REFERENCES users (id),
			created_at {TS} DEFAULT (CURRENT_TIMESTAMP) NOT NULL,
			CONSTRAINT uq_block_blocker_blocked UNIQUE (blocker_id, blocked_id))`,
		`CREATE INDEX ix_blocks_blocked_id ON blocks (blocked_id)`,
		`CREATE INDEX ix_blocks_blocker_id ON blocks (blocker_id)`,
		`CREATE TABLE reports (
			id {PK}, reporter_id INTEGER NOT NULL REFERENCES users (id), target_type VARCHAR(20) NOT NULL,
			target_id INTEGER NOT NULL, reason VARCHAR(20) NOT NULL, details TEXT, status VARCHAR(20) NOT NULL,
			created_at {TS} DEFAULT (CURRENT_TIMESTAMP) NOT NULL, resolved_at {TS},
			resolved_by_id INTEGER REFERENCES users (id))`,
		`CREATE INDEX ix_reports_reporter_id ON reports (reporter_id)`,
		`CREATE INDEX ix_reports_target ON reports (target_type, target_id)`,
		`ALTER TABLE listings ADD COLUMN is_hidden BOOLEAN NOT NULL DEFAULT false`,
		`ALTER TABLE roommate_profiles DROP COLUMN verified`,
		`ALTER TABLE users ADD COLUMN verification_code_hash VARCHAR(64)`,
		`ALTER TABLE users ADD COLUMN verification_code_expires_at {TS}`,
		`ALTER TABLE users ADD COLUMN verification_code_last_sent_at {TS}`,
		`ALTER TABLE users ADD COLUMN is_admin BOOLEAN NOT NULL DEFAULT false`,
	}},
	{"a1f2c3d4e5b6", []string{ // listing photos
		`ALTER TABLE listings ADD COLUMN photos JSON NOT NULL DEFAULT '[]'`,
	}},
	{"f3c8a1b2d4e6", []string{ // password reset
		`ALTER TABLE users ADD COLUMN password_reset_code_hash VARCHAR(64)`,
		`ALTER TABLE users ADD COLUMN password_reset_code_expires_at {TS}`,
		`ALTER TABLE users ADD COLUMN password_reset_code_last_sent_at {TS}`,
	}},
	{"cdf07a93edb2", []string{ // user avatar photo
		`ALTER TABLE users ADD COLUMN avatar_url VARCHAR(500)`,
		`ALTER TABLE users ADD COLUMN avatar_public_id VARCHAR(255)`,
	}},
	{"a03f39ddc2a7", []string{ // roommate profile banner photo
		`ALTER TABLE roommate_profiles ADD COLUMN banner_url VARCHAR(500)`,
		`ALTER TABLE roommate_profiles ADD COLUMN banner_public_id VARCHAR(255)`,
	}},
	{"9a860857a8d3", []string{ // user suspension
		`ALTER TABLE users ADD COLUMN is_suspended BOOLEAN NOT NULL DEFAULT false`,
	}},
	{"b2c3d4e5f6a7", []string{ // listing coordinates
		`ALTER TABLE listings ADD COLUMN latitude FLOAT`,
		`ALTER TABLE listings ADD COLUMN longitude FLOAT`,
	}},
	{"6c35864e1b28", []string{ // places table
		`CREATE TABLE places (
			id {PK}, name VARCHAR(200) NOT NULL, category VARCHAR(50) NOT NULL, address VARCHAR(300),
			latitude FLOAT NOT NULL, longitude FLOAT NOT NULL, emoji VARCHAR(8) NOT NULL,
			created_at {TS} DEFAULT (CURRENT_TIMESTAMP) NOT NULL)`,
		`CREATE INDEX ix_places_category ON places (category)`,
	}},
}

// HeadRevision is the newest revision this binary knows about.
func HeadRevision() string { return migrations[len(migrations)-1].rev }

func (d Dialect) render(stmt string) string {
	pk, ts := "INTEGER PRIMARY KEY", "DATETIME"
	if d == Postgres {
		pk, ts = "SERIAL PRIMARY KEY", "TIMESTAMP WITH TIME ZONE"
	}
	return strings.NewReplacer("{PK}", pk, "{TS}", ts).Replace(stmt)
}

// Migrate brings the database up to HeadRevision, applying only the revisions
// after whatever alembic_version currently records.
func (d *DB) Migrate(ctx context.Context) error {
	if _, err := d.Exec(ctx, `CREATE TABLE IF NOT EXISTS alembic_version (
		version_num VARCHAR(32) NOT NULL, CONSTRAINT alembic_version_pkc PRIMARY KEY (version_num))`); err != nil {
		return fmt.Errorf("creating alembic_version: %w", err)
	}

	var current string
	rows, err := d.Query(ctx, `SELECT version_num FROM alembic_version`)
	if err != nil {
		return err
	}
	for rows.Next() {
		if err := rows.Scan(&current); err != nil {
			rows.Close()
			return err
		}
	}
	rows.Close()

	start := 0
	if current != "" {
		start = -1
		for i, m := range migrations {
			if m.rev == current {
				start = i + 1
			}
		}
		if start < 0 {
			return fmt.Errorf("database is at unknown revision %q (this binary knows up to %s)", current, HeadRevision())
		}
	}

	for _, m := range migrations[start:] {
		err := d.InTx(ctx, func(tx Executor) error {
			for _, s := range m.stmts {
				if _, err := tx.Exec(ctx, d.Dialect.render(s)); err != nil {
					return fmt.Errorf("revision %s: %w\n%s", m.rev, err, s)
				}
			}
			if _, err := tx.Exec(ctx, `DELETE FROM alembic_version`); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO alembic_version (version_num) VALUES (?)`, m.rev)
			return err
		})
		if err != nil {
			return err
		}
	}
	return d.MigrateGo(ctx)
}

// goMigrations are changes made after the Python backend was retired. They are
// tracked in their own table (go_migrations) and deliberately do NOT touch
// alembic_version: the old Python service can still share this database during
// the cutover, and Alembic must keep seeing its own head revision or its
// `alembic upgrade head` start command would fail. Everything here is purely
// additive (new tables, nullable columns) so the Python models ignore it.
var goMigrations = []struct {
	name  string
	stmts []string
}{
	{"001_schools", []string{
		`CREATE TABLE schools (
			id {PK}, name VARCHAR(200) NOT NULL, type VARCHAR(30) NOT NULL, state VARCHAR(60) NOT NULL,
			town VARCHAR(120) NOT NULL, funding VARCHAR(30) NOT NULL, latitude FLOAT, longitude FLOAT,
			confidence VARCHAR(20) NOT NULL, source VARCHAR(30) NOT NULL,
			CONSTRAINT uq_schools_name UNIQUE (name))`,
		`CREATE INDEX ix_schools_state ON schools (state)`,
		`ALTER TABLE users ADD COLUMN school_id INTEGER`,
	}},
	{"002_school_google_place_id", []string{
		`ALTER TABLE schools ADD COLUMN google_place_id VARCHAR(255)`,
	}},
	{"003_user_activity", []string{
		`ALTER TABLE users ADD COLUMN last_login_at {TS}`,
		`ALTER TABLE users ADD COLUMN last_active_at {TS}`,
	}},
	// Users can post their own apartments. Existing (admin-made) listings are owner-less and
	// stay "approved"; a user's post starts "pending" until an admin reviews it.
	{"004_user_listings", []string{
		`ALTER TABLE listings ADD COLUMN owner_id INTEGER`,
		`ALTER TABLE listings ADD COLUMN status VARCHAR(20) NOT NULL DEFAULT 'approved'`,
		`ALTER TABLE listings ADD COLUMN description TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE listings ADD COLUMN address VARCHAR(300) NOT NULL DEFAULT ''`,
		`ALTER TABLE listings ADD COLUMN review_note VARCHAR(500)`,
		`CREATE INDEX ix_listings_owner_id ON listings (owner_id)`,
		`CREATE INDEX ix_listings_status ON listings (status)`,
	}},
	// A public, username-style handle chosen at sign-up (the full name stays private). Empty for
	// accounts made before this existed or in the app; unique ignoring case when set.
	{"005_display_name", []string{
		`ALTER TABLE users ADD COLUMN display_name VARCHAR(40) NOT NULL DEFAULT ''`,
		`CREATE UNIQUE INDEX uq_users_display_name ON users (LOWER(display_name)) WHERE display_name <> ''`,
	}},
	// One walkthrough video per listing, hosted on Cloudinary. The older boolean `video` column
	// ("has a video tour") is kept in step with it.
	{"006_listing_video", []string{
		`ALTER TABLE listings ADD COLUMN video_url VARCHAR(600)`,
		`ALTER TABLE listings ADD COLUMN video_public_id VARCHAR(255)`,
	}},
	// Crash and error reports sent by the app and website. Identical errors are grouped on a
	// fingerprint so a crash loop can't flood the table.
	{"008_client_errors", []string{
		`CREATE TABLE client_errors (
			id {PK}, fingerprint VARCHAR(64) NOT NULL, source VARCHAR(10) NOT NULL,
			message VARCHAR(600) NOT NULL, stack TEXT NOT NULL DEFAULT '', route VARCHAR(200) NOT NULL DEFAULT '',
			app_version VARCHAR(40) NOT NULL DEFAULT '', platform VARCHAR(40) NOT NULL DEFAULT '',
			user_id INTEGER, count INTEGER NOT NULL DEFAULT 1,
			first_seen_at {TS} NOT NULL, last_seen_at {TS} NOT NULL, resolved BOOLEAN NOT NULL DEFAULT false,
			CONSTRAINT uq_client_errors_fingerprint UNIQUE (fingerprint))`,
		`CREATE INDEX ix_client_errors_last_seen ON client_errors (last_seen_at)`,
	}},
	// Landlord identity checks. One row per person; an admin looks at the ID photo and approves or
	// rejects. The photo is stored as a private image and only ever shown to admins.
	{"009_landlord_verification", []string{
		`CREATE TABLE landlord_verifications (
			user_id INTEGER NOT NULL PRIMARY KEY, status VARCHAR(12) NOT NULL,
			phone VARCHAR(30) NOT NULL, id_type VARCHAR(20) NOT NULL,
			id_photo_public_id VARCHAR(255) NOT NULL DEFAULT '', note VARCHAR(500) NOT NULL DEFAULT '',
			submitted_at {TS} NOT NULL, reviewed_at {TS})`,
		`CREATE INDEX ix_landlord_verifications_status ON landlord_verifications (status, submitted_at)`,
	}},
	// Reviews of a home (and, through it, its landlord). One per person per listing; only people who
	// booked or messaged about the home may write one. listings.rating/reviews are kept in step.
	{"010_reviews", []string{
		`CREATE TABLE reviews (
			id {PK}, listing_id INTEGER NOT NULL REFERENCES listings (id), user_id INTEGER NOT NULL REFERENCES users (id),
			rating INTEGER NOT NULL, body VARCHAR(1000) NOT NULL DEFAULT '',
			created_at {TS} NOT NULL, updated_at {TS} NOT NULL,
			CONSTRAINT uq_reviews_listing_user UNIQUE (listing_id, user_id))`,
		`CREATE INDEX ix_reviews_listing ON reviews (listing_id, created_at)`,
	}},
	// A listing that looks like a copy of someone else's is held for an admin, with a pointer to the original.
	{"011_listing_flags", []string{
		`CREATE TABLE listing_flags (
			listing_id INTEGER NOT NULL PRIMARY KEY REFERENCES listings (id),
			duplicate_of INTEGER NOT NULL, created_at {TS} NOT NULL)`,
	}},
	// People trusted to check homes in person (cousins, campus ambassadors). An admin adds them.
	{"012_verifiers", []string{
		`CREATE TABLE verifiers (
			user_id INTEGER NOT NULL PRIMARY KEY REFERENCES users (id),
			kind VARCHAR(20) NOT NULL, campus VARCHAR(120) NOT NULL DEFAULT '',
			verified_count INTEGER NOT NULL DEFAULT 0, created_at {TS} NOT NULL)`,
	}},
	// What the person who filmed or visited a home found: its condition, water and power, whether the
	// landlord agreed to it being posted, and the landlord's number (private; used to catch reposts).
	{"013_listing_checklists", []string{
		`CREATE TABLE listing_checklists (
			listing_id INTEGER NOT NULL PRIMARY KEY REFERENCES listings (id),
			condition VARCHAR(20) NOT NULL DEFAULT '', water VARCHAR(20) NOT NULL DEFAULT '',
			power VARCHAR(20) NOT NULL DEFAULT '', permission BOOLEAN NOT NULL DEFAULT false,
			contact_phone VARCHAR(30) NOT NULL DEFAULT '', updated_at {TS} NOT NULL)`,
		`CREATE INDEX ix_listing_checklists_phone ON listing_checklists (contact_phone)`,
	}},
	// Campus landing pages: cribby.space/<slug> for one school, with its own WhatsApp group link.
	{"014_campuses", []string{
		`CREATE TABLE campuses (
			slug VARCHAR(40) NOT NULL PRIMARY KEY, school_id INTEGER NOT NULL REFERENCES schools (id),
			whatsapp_url VARCHAR(300) NOT NULL DEFAULT '', tagline VARCHAR(200) NOT NULL DEFAULT '',
			active BOOLEAN NOT NULL DEFAULT true, created_at {TS} NOT NULL)`,
	}},
	// Referral links for group leaders. A code belongs to one person; people who sign up with it are recorded
	// so we can count signups, requests and approved rentals through it.
	{"015_referrals", []string{
		`CREATE TABLE referral_codes (
			code VARCHAR(30) NOT NULL PRIMARY KEY, owner_id INTEGER NOT NULL REFERENCES users (id),
			label VARCHAR(120) NOT NULL DEFAULT '', campus_slug VARCHAR(40) NOT NULL DEFAULT '',
			active BOOLEAN NOT NULL DEFAULT true, created_at {TS} NOT NULL)`,
		`CREATE INDEX ix_referral_codes_owner ON referral_codes (owner_id)`,
		`CREATE TABLE referrals (
			user_id INTEGER NOT NULL PRIMARY KEY REFERENCES users (id),
			code VARCHAR(30) NOT NULL, created_at {TS} NOT NULL)`,
		`CREATE INDEX ix_referrals_code ON referrals (code)`,
	}},
	// Public scam alerts: students report fake agents and landlords. An admin approves each one before it is
	// public; the suspect's phone is kept in full but only shown masked.
	{"016_scam_alerts", []string{
		`CREATE TABLE scam_alerts (
			id {PK}, user_id INTEGER NOT NULL REFERENCES users (id), kind VARCHAR(20) NOT NULL,
			suspect_name VARCHAR(120) NOT NULL DEFAULT '', suspect_phone VARCHAR(30) NOT NULL DEFAULT '',
			area VARCHAR(120) NOT NULL DEFAULT '', details TEXT NOT NULL,
			status VARCHAR(10) NOT NULL DEFAULT 'pending', review_note VARCHAR(500) NOT NULL DEFAULT '',
			created_at {TS} NOT NULL, reviewed_at {TS})`,
		`CREATE INDEX ix_scam_alerts_status ON scam_alerts (status, created_at)`,
		`CREATE INDEX ix_scam_alerts_phone ON scam_alerts (suspect_phone)`,
		`CREATE INDEX ix_scam_alerts_user ON scam_alerts (user_id, created_at)`,
	}},
	// Reviews can also score the water, the power and the landlord separately (0 = not rated).
	{"017_review_scores", []string{
		`ALTER TABLE reviews ADD COLUMN water INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE reviews ADD COLUMN power INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE reviews ADD COLUMN landlord INTEGER NOT NULL DEFAULT 0`,
	}},
	// Student marketplace: used mattresses, fans, fridges and so on. Items go live at once; reports hide them.
	{"018_market_items", []string{
		`CREATE TABLE market_items (
			id {PK}, user_id INTEGER NOT NULL REFERENCES users (id),
			title VARCHAR(120) NOT NULL, description TEXT NOT NULL DEFAULT '', category VARCHAR(20) NOT NULL,
			condition VARCHAR(10) NOT NULL, price INTEGER NOT NULL DEFAULT 0,
			latitude FLOAT, longitude FLOAT, area VARCHAR(120) NOT NULL DEFAULT '',
			contact_phone VARCHAR(30) NOT NULL, leaving_soon BOOLEAN NOT NULL DEFAULT false,
			photos JSON NOT NULL, status VARCHAR(10) NOT NULL DEFAULT 'active',
			created_at {TS} NOT NULL, updated_at {TS} NOT NULL)`,
		`CREATE INDEX ix_market_items_status ON market_items (status, category, created_at)`,
		`CREATE INDEX ix_market_items_user ON market_items (user_id, created_at)`,
	}},
	// Vendors: businesses near campus (laundry, food, internet, printing, braiding, snacks...). Anyone can submit
	// one; an admin approves it. featured_until puts a paid vendor at the top of nearby results.
	{"019_vendors", []string{
		`CREATE TABLE vendors (
			id {PK}, owner_id INTEGER REFERENCES users (id), name VARCHAR(120) NOT NULL, category VARCHAR(20) NOT NULL,
			description VARCHAR(500) NOT NULL DEFAULT '', phone VARCHAR(30) NOT NULL DEFAULT '',
			address VARCHAR(200) NOT NULL DEFAULT '', latitude FLOAT NOT NULL, longitude FLOAT NOT NULL,
			student_run BOOLEAN NOT NULL DEFAULT false, status VARCHAR(10) NOT NULL DEFAULT 'pending',
			review_note VARCHAR(500) NOT NULL DEFAULT '', featured_until {TS},
			created_at {TS} NOT NULL)`,
		`CREATE INDEX ix_vendors_status ON vendors (status, category)`,
		`CREATE INDEX ix_vendors_owner ON vendors (owner_id, created_at)`,
	}},
	// What people search for around campus, so vendors can be shown real demand. Locations are rounded to ~1 km.
	{"020_search_events", []string{
		`CREATE TABLE search_events (
			id {PK}, kind VARCHAR(10) NOT NULL, label VARCHAR(80) NOT NULL, school_id INTEGER,
			lat FLOAT NOT NULL, lng FLOAT NOT NULL, created_at {TS} NOT NULL)`,
		`CREATE INDEX ix_search_events_time ON search_events (created_at)`,
	}},
	// Boosted listings: a landlord pays (by transfer, for now) and an admin sets how many days the listing ranks first.
	{"021_listing_boosts", []string{
		`CREATE TABLE listing_boosts (
			listing_id INTEGER NOT NULL PRIMARY KEY REFERENCES listings (id),
			boosted_until {TS} NOT NULL, created_at {TS} NOT NULL)`,
	}},
	// A verifier earns credit once per home, so marking it verified, un-verified and verified again can't pad their count.
	{"022_verifier_credits", []string{
		`CREATE TABLE verifier_credits (
			listing_id INTEGER NOT NULL REFERENCES listings (id), user_id INTEGER NOT NULL REFERENCES users (id),
			created_at {TS} NOT NULL, PRIMARY KEY (listing_id, user_id))`,
	}},
	// Student ID checks for people without a university email: a photo of a student ID, looked at by an admin.
	{"023_student_verifications", []string{
		`CREATE TABLE student_verifications (
			user_id INTEGER NOT NULL PRIMARY KEY REFERENCES users (id), status VARCHAR(12) NOT NULL,
			school VARCHAR(120) NOT NULL, id_photo_public_id VARCHAR(255) NOT NULL DEFAULT '',
			note VARCHAR(500) NOT NULL DEFAULT '', submitted_at {TS} NOT NULL, reviewed_at {TS})`,
		`CREATE INDEX ix_student_verifications_status ON student_verifications (status, submitted_at)`,
	}},
	// Marketplace orders with the money held by Cribby until the buyer has the item. Every change is also written to order_events.
	{"024_orders", []string{
		`CREATE TABLE orders (
			id {PK}, item_id INTEGER NOT NULL REFERENCES market_items (id),
			buyer_id INTEGER NOT NULL REFERENCES users (id), seller_id INTEGER NOT NULL REFERENCES users (id),
			title VARCHAR(120) NOT NULL, amount INTEGER NOT NULL, fee INTEGER NOT NULL, seller_amount INTEGER NOT NULL,
			status VARCHAR(20) NOT NULL, reference VARCHAR(60) NOT NULL, payment_url TEXT NOT NULL DEFAULT '',
			buyer_phone VARCHAR(30) NOT NULL DEFAULT '', seller_phone VARCHAR(30) NOT NULL DEFAULT '',
			dispute_reason VARCHAR(500) NOT NULL DEFAULT '', resolution_note VARCHAR(500) NOT NULL DEFAULT '',
			payout_status VARCHAR(10) NOT NULL DEFAULT 'none', payout_reference VARCHAR(120) NOT NULL DEFAULT '',
			created_at {TS} NOT NULL, updated_at {TS} NOT NULL, paid_at {TS}, handed_over_at {TS},
			auto_release_at {TS}, completed_at {TS},
			CONSTRAINT uq_orders_reference UNIQUE (reference))`,
		`CREATE INDEX ix_orders_buyer ON orders (buyer_id, created_at)`,
		`CREATE INDEX ix_orders_seller ON orders (seller_id, created_at)`,
		`CREATE INDEX ix_orders_item ON orders (item_id, status)`,
		`CREATE INDEX ix_orders_status ON orders (status, auto_release_at)`,
		`CREATE TABLE order_events (
			id {PK}, order_id INTEGER NOT NULL REFERENCES orders (id), actor_id INTEGER,
			event VARCHAR(30) NOT NULL, note VARCHAR(500) NOT NULL DEFAULT '', created_at {TS} NOT NULL)`,
		`CREATE INDEX ix_order_events_order ON order_events (order_id, created_at)`,
		`CREATE TABLE payout_accounts (
			user_id INTEGER NOT NULL PRIMARY KEY REFERENCES users (id),
			bank_name VARCHAR(60) NOT NULL, account_number VARCHAR(10) NOT NULL, account_name VARCHAR(100) NOT NULL,
			updated_at {TS} NOT NULL)`,
	}},
	{"025_deposits", []string{
		`CREATE TABLE deposits (
			id {PK}, booking_id INTEGER NOT NULL REFERENCES bookings (id), listing_id INTEGER NOT NULL REFERENCES listings (id),
			tenant_id INTEGER NOT NULL REFERENCES users (id), landlord_id INTEGER NOT NULL REFERENCES users (id),
			title VARCHAR(200) NOT NULL, amount INTEGER NOT NULL, fee INTEGER NOT NULL, landlord_amount INTEGER NOT NULL,
			status VARCHAR(20) NOT NULL, reference VARCHAR(60) NOT NULL, payment_url TEXT NOT NULL DEFAULT '',
			tenant_phone VARCHAR(30) NOT NULL DEFAULT '', move_in_date DATE NOT NULL,
			dispute_reason VARCHAR(500) NOT NULL DEFAULT '', resolution_note VARCHAR(500) NOT NULL DEFAULT '',
			payout_status VARCHAR(10) NOT NULL DEFAULT 'none', payout_reference VARCHAR(120) NOT NULL DEFAULT '',
			created_at {TS} NOT NULL, updated_at {TS} NOT NULL, paid_at {TS}, auto_release_at {TS}, completed_at {TS},
			CONSTRAINT uq_deposits_reference UNIQUE (reference))`,
		`CREATE INDEX ix_deposits_tenant ON deposits (tenant_id, created_at)`,
		`CREATE INDEX ix_deposits_landlord ON deposits (landlord_id, created_at)`,
		`CREATE INDEX ix_deposits_booking ON deposits (booking_id, status)`,
		`CREATE INDEX ix_deposits_status ON deposits (status, auto_release_at)`,
	}},
	{"026_listing_views", []string{
		`CREATE TABLE listing_views (
			id {PK}, listing_id INTEGER NOT NULL REFERENCES listings (id), viewer VARCHAR(64) NOT NULL, day VARCHAR(10) NOT NULL,
			CONSTRAINT uq_listing_views UNIQUE (listing_id, viewer, day))`,
		`CREATE INDEX ix_listing_views_day ON listing_views (listing_id, day)`,
	}},
	{"027_saved_searches", []string{
		`CREATE TABLE saved_searches (
			id {PK}, user_id INTEGER NOT NULL REFERENCES users (id), name VARCHAR(80) NOT NULL,
			max_price INTEGER, max_walk INTEGER, room_type VARCHAR(40) NOT NULL DEFAULT '', amenities VARCHAR(500) NOT NULL DEFAULT '',
			verified_only BOOLEAN NOT NULL DEFAULT false, landlord_verified_only BOOLEAN NOT NULL DEFAULT false,
			water VARCHAR(10) NOT NULL DEFAULT '', power VARCHAR(10) NOT NULL DEFAULT '',
			created_at {TS} NOT NULL, last_sent_at {TS})`,
		`CREATE INDEX ix_saved_searches_user ON saved_searches (user_id)`,
		`CREATE TABLE saved_search_seen (
			search_id INTEGER NOT NULL REFERENCES saved_searches (id), listing_id INTEGER NOT NULL,
			PRIMARY KEY (search_id, listing_id))`,
	}},
	// Fingerprints of listing photos, to spot someone else's pictures being reposted.
	{"028_photo_hashes", []string{
		`CREATE TABLE listing_photo_hashes (
			photo_id VARCHAR(64) NOT NULL PRIMARY KEY, listing_id INTEGER NOT NULL REFERENCES listings (id), hash BIGINT NOT NULL)`,
		`CREATE INDEX ix_listing_photo_hashes_listing ON listing_photo_hashes (listing_id)`,
	}},
	// Free featured spots verifiers have used. Kept when the home is deleted, so the allowance still counts.
	{"029_perk_boosts", []string{
		`CREATE TABLE perk_boosts (
			id {PK}, user_id INTEGER NOT NULL REFERENCES users (id), listing_id INTEGER NOT NULL, created_at {TS} NOT NULL)`,
		`CREATE INDEX ix_perk_boosts_user ON perk_boosts (user_id, created_at)`,
	}},
	{"030_success_stories", []string{
		`CREATE TABLE success_stories (
			id {PK}, user_id INTEGER NOT NULL REFERENCES users (id), kind VARCHAR(10) NOT NULL,
			campus VARCHAR(120) NOT NULL DEFAULT '', body VARCHAR(500) NOT NULL,
			status VARCHAR(10) NOT NULL DEFAULT 'pending', created_at {TS} NOT NULL)`,
		`CREATE INDEX ix_success_stories_status ON success_stories (status, created_at)`,
	}},
	{"031_rent_teams", []string{
		`CREATE TABLE rent_teams (id {PK}, created_at {TS} NOT NULL)`,
		`CREATE TABLE rent_team_members (
			team_id INTEGER NOT NULL REFERENCES rent_teams (id), user_id INTEGER NOT NULL REFERENCES users (id),
			joined BOOLEAN NOT NULL, created_at {TS} NOT NULL, PRIMARY KEY (team_id, user_id))`,
		`CREATE UNIQUE INDEX uq_rent_team_members_joined ON rent_team_members (user_id) WHERE joined`,
		`CREATE TABLE rent_team_homes (
			team_id INTEGER NOT NULL REFERENCES rent_teams (id), listing_id INTEGER NOT NULL REFERENCES listings (id),
			user_id INTEGER NOT NULL REFERENCES users (id), created_at {TS} NOT NULL, PRIMARY KEY (team_id, listing_id, user_id))`,
	}},
	// Buying for someone else: they collect the item and confirm it. Empty for an ordinary order.
	{"032_order_recipient", []string{
		`ALTER TABLE orders ADD COLUMN recipient_id INTEGER`,
		`CREATE INDEX ix_orders_recipient ON orders (recipient_id)`,
	}},
	// A paid or part-time marketer: their referral code, monthly targets, tasks and the work they log.
	{"033_marketers", []string{
		`CREATE TABLE marketers (
			user_id INTEGER PRIMARY KEY REFERENCES users (id), code VARCHAR(30) NOT NULL,
			start_date VARCHAR(10) NOT NULL, created_at {TS} NOT NULL)`,
		`CREATE TABLE marketer_targets (
			user_id INTEGER NOT NULL REFERENCES users (id), month_no INTEGER NOT NULL,
			homes INTEGER NOT NULL, signups INTEGER NOT NULL, groups_reached INTEGER NOT NULL, stories INTEGER NOT NULL,
			PRIMARY KEY (user_id, month_no))`,
		`CREATE TABLE marketer_tasks (
			id {PK}, user_id INTEGER NOT NULL REFERENCES users (id), title VARCHAR(200) NOT NULL, details TEXT NOT NULL,
			due_date VARCHAR(10) NOT NULL, done BOOLEAN NOT NULL, note TEXT NOT NULL, created_at {TS} NOT NULL)`,
		`CREATE INDEX ix_marketer_tasks_user ON marketer_tasks (user_id)`,
		`CREATE TABLE marketer_entries (
			id {PK}, user_id INTEGER NOT NULL REFERENCES users (id), kind VARCHAR(10) NOT NULL, title VARCHAR(200) NOT NULL,
			detail TEXT NOT NULL, people INTEGER NOT NULL, created_at {TS} NOT NULL)`,
		`CREATE INDEX ix_marketer_entries_user ON marketer_entries (user_id, created_at)`,
	}},
	// Staff roles: what each staff member may do, and a log of the changes staff make.
	// Everyone who was an admin before roles existed becomes an owner, so nobody loses access.
	{"034_staff_roles", []string{
		`ALTER TABLE users ADD COLUMN staff_role VARCHAR(20)`,
		`UPDATE users SET staff_role = 'owner' WHERE is_admin = true`,
		`CREATE TABLE staff_audit (
			id {PK}, staff_id INTEGER NOT NULL, role VARCHAR(20) NOT NULL, action VARCHAR(120) NOT NULL,
			path VARCHAR(300) NOT NULL, status INTEGER NOT NULL, created_at {TS} NOT NULL)`,
		`CREATE INDEX ix_staff_audit_created ON staff_audit (created_at)`,
		`CREATE INDEX ix_staff_audit_staff ON staff_audit (staff_id, created_at)`,
	}},
	// Staff sessions: the admin dashboard signs staff in for at most 12 hours, and they can be ended at once.
	{"035_staff_sessions", []string{
		`CREATE TABLE staff_sessions (
			id {PK}, user_id INTEGER NOT NULL, token_hash VARCHAR(64) NOT NULL, device VARCHAR(200) NOT NULL,
			ip VARCHAR(64) NOT NULL, created_at {TS} NOT NULL, last_seen_at {TS} NOT NULL, expires_at {TS} NOT NULL,
			revoked BOOLEAN NOT NULL)`,
		`CREATE UNIQUE INDEX uq_staff_sessions_token ON staff_sessions (token_hash)`,
		`CREATE INDEX ix_staff_sessions_user ON staff_sessions (user_id, created_at)`,
	}},
	// Landlords look up conversations and bookings by listing, so index those.
	{"007_owner_inbox_indexes", []string{
		`CREATE INDEX IF NOT EXISTS ix_conversations_listing_id ON conversations (listing_id)`,
		`CREATE INDEX IF NOT EXISTS ix_bookings_listing_id ON bookings (listing_id)`,
	}},
	// Private staff notes on a user or home, and reply templates the whole team shares.
	{"036_staff_notes_templates", []string{
		`CREATE TABLE staff_notes (
			id {PK}, target_type VARCHAR(20) NOT NULL, target_id INTEGER NOT NULL, author_id INTEGER NOT NULL,
			body VARCHAR(2000) NOT NULL, created_at {TS} NOT NULL)`,
		`CREATE INDEX ix_staff_notes_target ON staff_notes (target_type, target_id, created_at)`,
		`CREATE TABLE reply_templates (
			id {PK}, title VARCHAR(80) NOT NULL, body VARCHAR(2000) NOT NULL, author_id INTEGER NOT NULL,
			created_at {TS} NOT NULL)`,
	}},
	// Phones that get push notifications (Expo push tokens), one row per phone.
	{"037_push_tokens", []string{
		`CREATE TABLE push_tokens (
			id {PK}, user_id INTEGER NOT NULL, token VARCHAR(200) NOT NULL, platform VARCHAR(20) NOT NULL,
			created_at {TS} NOT NULL)`,
		`CREATE UNIQUE INDEX uq_push_tokens_token ON push_tokens (token)`,
		`CREATE INDEX ix_push_tokens_user ON push_tokens (user_id)`,
	}},
	// Cribby Agents: students who find, check and show homes, paid by Cribby (never by students).
	{"038_agents", []string{
		`CREATE TABLE agents (
			user_id INTEGER NOT NULL PRIMARY KEY, status VARCHAR(20) NOT NULL, school VARCHAR(150) NOT NULL,
			phone VARCHAR(30) NOT NULL, area VARCHAR(200) NOT NULL, why VARCHAR(1000) NOT NULL,
			referral_code VARCHAR(40) NOT NULL DEFAULT '', agent_rank VARCHAR(20) NOT NULL DEFAULT 'agent',
			staff_note VARCHAR(500) NOT NULL DEFAULT '', created_at {TS} NOT NULL, decided_at {TS})`,
		`CREATE INDEX ix_agents_status ON agents (status, created_at)`,
		`CREATE TABLE agent_earnings (
			id {PK}, agent_id INTEGER NOT NULL, kind VARCHAR(20) NOT NULL, ref_id INTEGER NOT NULL,
			amount INTEGER NOT NULL, note VARCHAR(200) NOT NULL, status VARCHAR(10) NOT NULL,
			reference VARCHAR(100) NOT NULL DEFAULT '', created_at {TS} NOT NULL, paid_at {TS})`,
		`CREATE UNIQUE INDEX uq_agent_earnings_ref ON agent_earnings (kind, ref_id)`,
		`CREATE INDEX ix_agent_earnings_agent ON agent_earnings (agent_id, created_at)`,
		`CREATE TABLE agent_settings (name VARCHAR(40) NOT NULL PRIMARY KEY, amount INTEGER NOT NULL)`,
	}},
	// Cribby serves any African country: schools, people, homes and marketplace items get a country
	// (everything before this was Nigerian), and payments remember their currency.
	{"039_countries", []string{
		`ALTER TABLE schools ADD COLUMN country VARCHAR(2) NOT NULL DEFAULT 'NG'`,
		`ALTER TABLE users ADD COLUMN country VARCHAR(2) NOT NULL DEFAULT 'NG'`,
		`ALTER TABLE listings ADD COLUMN country VARCHAR(2) NOT NULL DEFAULT 'NG'`,
		`ALTER TABLE market_items ADD COLUMN country VARCHAR(2) NOT NULL DEFAULT 'NG'`,
		`ALTER TABLE orders ADD COLUMN currency VARCHAR(3) NOT NULL DEFAULT 'NGN'`,
		`ALTER TABLE deposits ADD COLUMN currency VARCHAR(3) NOT NULL DEFAULT 'NGN'`,
		`ALTER TABLE agent_earnings ADD COLUMN currency VARCHAR(3) NOT NULL DEFAULT 'NGN'`,
		`CREATE INDEX ix_schools_country ON schools (country)`,
		`CREATE INDEX ix_listings_country ON listings (country)`,
	}},
	{"040_live_countries", []string{
		`CREATE TABLE live_countries (code VARCHAR(2) PRIMARY KEY)`,
		`INSERT INTO live_countries (code) VALUES ('NG')`,
	}},
	// The notification box: a copy of every notification, so people see them on the web too.
	{"041_notifications", []string{
		`CREATE TABLE notifications (
			id {PK}, user_id INTEGER NOT NULL, title VARCHAR(120) NOT NULL, body VARCHAR(400) NOT NULL DEFAULT '',
			url VARCHAR(300) NOT NULL DEFAULT '', read_at {TS}, created_at {TS} NOT NULL)`,
		`CREATE INDEX ix_notifications_user ON notifications (user_id, created_at)`,
	}},
	// One-time codes that carry a sign-in from cribby.space to admin./agent./marketing.cribby.space
	// (browsers don't share sign-ins between addresses). Valid for a minute, used once.
	{"042_login_handoffs", []string{
		`CREATE TABLE login_handoffs (
			code_hash VARCHAR(64) NOT NULL PRIMARY KEY, user_id INTEGER NOT NULL, site VARCHAR(12) NOT NULL,
			expires_at {TS} NOT NULL, used BOOLEAN NOT NULL DEFAULT false)`,
	}},
	// Admin-set growth targets for the marketing dashboard: what good launch looks like on one campus.
	{"043_marketing_target", []string{
		`CREATE TABLE marketing_targets (name VARCHAR(40) NOT NULL PRIMARY KEY, target INTEGER NOT NULL)`,
	}},
	// User listing reward: any user (not just agents) gets paid when Cribby confirms their posted home.
	{"044_user_listing_reward", []string{
		`CREATE TABLE user_listing_reward_settings (name VARCHAR(40) NOT NULL PRIMARY KEY, amount INTEGER NOT NULL)`,
		`CREATE TABLE user_earnings (
			id {PK}, user_id INTEGER NOT NULL REFERENCES users (id), kind VARCHAR(20) NOT NULL,
			ref_id INTEGER NOT NULL, amount INTEGER NOT NULL, currency VARCHAR(3) NOT NULL DEFAULT 'NGN',
			note VARCHAR(200) NOT NULL DEFAULT '', status VARCHAR(10) NOT NULL DEFAULT 'owed',
			reference VARCHAR(100) NOT NULL DEFAULT '', created_at {TS} NOT NULL, paid_at {TS})`,
		`CREATE UNIQUE INDEX uq_user_earnings_ref ON user_earnings (kind, ref_id)`,
		`CREATE INDEX ix_user_earnings_user ON user_earnings (user_id, created_at)`,
		`CREATE INDEX ix_user_earnings_status ON user_earnings (status)`,
	}},
	// Room facts students filter on: when it is free (YYYY-MM-DD, '' = now), rooms, how many it fits, who it suits.
	{"045_listing_room_facts", []string{
		`ALTER TABLE listings ADD COLUMN available_from VARCHAR(10) NOT NULL DEFAULT ''`,
		`ALTER TABLE listings ADD COLUMN bedrooms INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE listings ADD COLUMN bathrooms INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE listings ADD COLUMN capacity INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE listings ADD COLUMN gender VARCHAR(10) NOT NULL DEFAULT ''`,
	}},
	// Payroll (owner only): staff salaries, one pay run per month, one payslip per person per run.
	// The user columns have no foreign key so pay records survive an account being erased.
	{"046_payroll", []string{
		`CREATE TABLE staff_salaries (
			user_id INTEGER NOT NULL PRIMARY KEY, monthly_amount INTEGER NOT NULL DEFAULT 0,
			currency VARCHAR(3) NOT NULL DEFAULT 'NGN', bank_name VARCHAR(80) NOT NULL DEFAULT '',
			account_number VARCHAR(20) NOT NULL DEFAULT '', account_name VARCHAR(120) NOT NULL DEFAULT '',
			note VARCHAR(200) NOT NULL DEFAULT '', active BOOLEAN NOT NULL DEFAULT true, updated_at {TS} NOT NULL)`,
		`CREATE TABLE pay_runs (id {PK}, period VARCHAR(7) NOT NULL, created_by INTEGER, created_at {TS} NOT NULL)`,
		`CREATE UNIQUE INDEX uq_pay_runs_period ON pay_runs (period)`,
		`CREATE TABLE payslips (
			id {PK}, run_id INTEGER NOT NULL REFERENCES pay_runs (id), user_id INTEGER NOT NULL,
			base INTEGER NOT NULL, bonus INTEGER NOT NULL DEFAULT 0, deduction INTEGER NOT NULL DEFAULT 0,
			currency VARCHAR(3) NOT NULL DEFAULT 'NGN', note VARCHAR(200) NOT NULL DEFAULT '',
			bank_name VARCHAR(80) NOT NULL DEFAULT '', account_number VARCHAR(20) NOT NULL DEFAULT '',
			account_name VARCHAR(120) NOT NULL DEFAULT '', status VARCHAR(10) NOT NULL DEFAULT 'owed',
			reference VARCHAR(100) NOT NULL DEFAULT '', paid_at {TS})`,
		`CREATE UNIQUE INDEX uq_payslips_run_user ON payslips (run_id, user_id)`,
		`CREATE INDEX ix_payslips_user ON payslips (user_id)`,
	}},
	// Agent areas: the schools an agent covers. A home belongs to the nearest school, so the agent for that
	// school is the one who visits it.
	{"047_agent_areas", []string{
		`CREATE TABLE agent_areas (
			agent_id INTEGER NOT NULL, school_id INTEGER NOT NULL, created_at {TS} NOT NULL,
			PRIMARY KEY (agent_id, school_id))`,
		`CREATE INDEX ix_agent_areas_school ON agent_areas (school_id)`,
	}},
	// When a home went live, so "live for 30 days" counts from approval, not from when it was first posted.
	{"048_listing_approved_at", []string{
		`ALTER TABLE listings ADD COLUMN approved_at {TS}`,
		`UPDATE listings SET approved_at = created_at WHERE status = 'approved'`,
	}},
	// In parts of Nigeria and Africa rent is paid per year. price_per and total are for the chosen period.
	{"049_listing_rent_period", []string{
		`ALTER TABLE listings ADD COLUMN rent_period VARCHAR(10) NOT NULL DEFAULT 'month'`,
	}},
	// Visitors: a random id each phone or browser makes for itself. No name, email or IP is kept.
	{"050_visitors", []string{
		`CREATE TABLE visitors (
			visitor VARCHAR(64) PRIMARY KEY, platform VARCHAR(8) NOT NULL, first_day VARCHAR(10) NOT NULL,
			last_day VARCHAR(10) NOT NULL, signed_in BOOLEAN NOT NULL DEFAULT FALSE, country VARCHAR(2) NOT NULL DEFAULT '')`,
		`CREATE TABLE visitor_days (
			visitor VARCHAR(64) NOT NULL, day VARCHAR(10) NOT NULL, platform VARCHAR(8) NOT NULL,
			PRIMARY KEY (visitor, day))`,
		`CREATE INDEX ix_visitor_days_day ON visitor_days (day, platform)`,
	}},
	// Email marketing: campaigns the team writes, who each one reached, and people who unsubscribed.
	{"054_email_marketing", []string{
		`ALTER TABLE users ADD COLUMN marketing_opt_out BOOLEAN NOT NULL DEFAULT FALSE`,
		`CREATE TABLE email_campaigns (
			id {PK}, subject VARCHAR(150) NOT NULL, body TEXT NOT NULL, button VARCHAR(40) NOT NULL DEFAULT '',
			button_url VARCHAR(300) NOT NULL DEFAULT '', audience VARCHAR(12) NOT NULL, status VARCHAR(10) NOT NULL,
			total INTEGER NOT NULL DEFAULT 0, sent INTEGER NOT NULL DEFAULT 0, failed INTEGER NOT NULL DEFAULT 0,
			created_by INTEGER NOT NULL, created_at {TS} NOT NULL, started_at {TS}, finished_at {TS})`,
		`CREATE TABLE email_campaign_sends (
			campaign_id INTEGER NOT NULL, user_id INTEGER NOT NULL, ok BOOLEAN NOT NULL, sent_at {TS} NOT NULL,
			PRIMARY KEY (campaign_id, user_id))`,
		`CREATE INDEX ix_email_sends_day ON email_campaign_sends (sent_at)`,
	}},
	// The owner's ideas list: things to build later, kept in order and moved from Idea to Next to Building to Shipped.
	{"052_ideas", []string{
		`CREATE TABLE ideas (
			id {PK}, title VARCHAR(160) NOT NULL, notes VARCHAR(4000) NOT NULL DEFAULT '',
			status VARCHAR(10) NOT NULL DEFAULT 'idea', impact INTEGER NOT NULL DEFAULT 0, effort INTEGER NOT NULL DEFAULT 0,
			position INTEGER NOT NULL DEFAULT 0, created_at {TS} NOT NULL, updated_at {TS} NOT NULL)`,
		`CREATE INDEX ix_ideas_status ON ideas (status, position)`,
	}},
	// Which hour of the day (UTC) a visitor first opened Cribby that day, for "busiest hours". -1 = not known (older rows).
	{"053_visitor_hours", []string{
		`ALTER TABLE visitor_days ADD COLUMN hour INTEGER NOT NULL DEFAULT -1`,
	}},
	// Invite a friend: every signed-in person gets a personal code; a friend who rents through it earns them a reward.
	// Personal codes are kept apart from the group-leader codes an admin makes.
	{"051_personal_referral_codes", []string{
		`ALTER TABLE referral_codes ADD COLUMN personal BOOLEAN NOT NULL DEFAULT FALSE`,
	}},
}

// MigrateGo applies pending Go-only migrations; call it after Migrate.
func (d *DB) MigrateGo(ctx context.Context) error {
	if _, err := d.Exec(ctx, `CREATE TABLE IF NOT EXISTS go_migrations (name VARCHAR(100) NOT NULL PRIMARY KEY)`); err != nil {
		return fmt.Errorf("creating go_migrations: %w", err)
	}
	for _, m := range goMigrations {
		var n int
		if err := d.QueryRow(ctx, `SELECT COUNT(*) FROM go_migrations WHERE name = ?`, m.name).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		err := d.InTx(ctx, func(tx Executor) error {
			for _, s := range m.stmts {
				if _, err := tx.Exec(ctx, d.Dialect.render(s)); err != nil {
					return fmt.Errorf("go migration %s: %w\n%s", m.name, err, s)
				}
			}
			_, err := tx.Exec(ctx, `INSERT INTO go_migrations (name) VALUES (?)`, m.name)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// MarkApplied records a named one-off job (e.g. a data load) as done and
// reports whether it had already run.
func (d *DB) MarkApplied(ctx context.Context, tx Executor, name string) (alreadyDone bool, err error) {
	var n int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM go_migrations WHERE name = ?`, name).Scan(&n); err != nil {
		return false, err
	}
	if n > 0 {
		return true, nil
	}
	_, err = tx.Exec(ctx, `INSERT INTO go_migrations (name) VALUES (?)`, name)
	return false, err
}
