// Package api is the HTTP layer: routing, auth, validation and the handlers
// for every endpoint of the original FastAPI app, under the same /api/v1 paths.
package api

import (
	"campus-backend/internal/push"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"campus-backend/internal/ai"
	"campus-backend/internal/config"
	"campus-backend/internal/db"
	"campus-backend/internal/email"
	"campus-backend/internal/google"
	"campus-backend/internal/model"
	"campus-backend/internal/payments"
	"campus-backend/internal/security"
	"campus-backend/internal/storage"
	"campus-backend/internal/store"
)

type Server struct {
	cfg    *config.Settings
	DB     *db.DB
	mail   email.Sender
	photos storage.Storage
	maps   *google.Client
	// assistant is the OpenRouter-backed Cribby AI; chats rate-limits it per user.
	assistant  *ai.Client
	images     *ai.ImageSet // draws marketing pictures; nil or unconfigured = the button explains it is off
	imageLimit *chatLimiter
	adviceJobs adviceJobs        // pictures per admin per hour: each one uses Eden credit
	push       push.Sender       // phone notifications; nil turns them off
	pay        payments.Provider // card payments for marketplace orders; off when no key is set
	chats      *chatLimiter
	errReports *attemptLimiter // per-address cap on client error reports
	auth       *authLimits     // throttles sign-in, sign-up, password reset and code guessing
	mapsLimit  *chatLimiter    // per-user cap on Google-backed calls (Google bills per request)
	log        *slog.Logger
	mux        *http.ServeMux
}

func New(cfg *config.Settings, database *db.DB, mail email.Sender, photos storage.Storage, maps *google.Client, assistant *ai.Client, log *slog.Logger) *Server {
	s := &Server{pay: payments.NewPaystack(cfg.PaystackSecretKey), cfg: cfg, DB: database, mail: mail, photos: photos, maps: maps, assistant: assistant, chats: newChatLimiter(), imageLimit: newLimiter(20, time.Hour), auth: newAuthLimits(), errReports: newAttemptLimiter(time.Hour), mapsLimit: newLimiter(150, 10*time.Minute), log: log, mux: http.NewServeMux()}
	s.push = push.NewExpo(cfg.ExpoAccessToken)
	s.mail = pushingMailer{Sender: mail, s: s}
	s.routes()
	return s
}

// WithPayments swaps the payment processor (tests use a fake).
func (s *Server) WithPayments(p payments.Provider) *Server {
	s.pay = p
	return s
}

// Handler is the fully wrapped http.Handler.
func (s *Server) Handler() http.Handler {
	return s.recoverer(s.cors(s.accessLog(s.mux)))
}

func (s *Server) routes() {
	p := s.cfg.APIV1Str
	m := s.mux

	m.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	m.HandleFunc("GET /health/ready", s.ready)

	// crash / error reports from the app and website (public, throttled) and the admin view of them
	m.Handle("POST "+p+"/client-errors", s.h(s.reportClientError))
	m.Handle("GET "+p+"/admin/client-errors", s.h(s.adminClientErrors))
	m.Handle("PATCH "+p+"/admin/client-errors/{error_id}", s.h(s.adminResolveClientError))
	m.Handle("DELETE "+p+"/admin/client-errors/{error_id}", s.h(s.adminDeleteClientError))
	m.Handle("DELETE "+p+"/admin/users/{user_id}", s.h(s.adminDeleteUser))
	m.Handle("DELETE "+p+"/admin/listings/{listing_id}", s.h(s.adminEraseListing))
	m.Handle("DELETE "+p+"/admin/bookings/{booking_id}", s.h(s.adminDeleteBooking))
	m.Handle("DELETE "+p+"/admin/vendors/{vendor_id}", s.h(s.adminDeleteVendor))
	m.Handle("DELETE "+p+"/admin/scam-alerts/{alert_id}", s.h(s.adminDeleteScamAlert))
	m.Handle("DELETE "+p+"/admin/referrals/{code}", s.h(s.adminDeleteReferral))

	// auth
	m.Handle("POST "+p+"/auth/signup", s.h(s.signup))
	m.Handle("POST "+p+"/auth/login", s.h(s.login))
	m.Handle("GET "+p+"/auth/portals", s.h(s.myPortals))
	m.Handle("POST "+p+"/auth/handoff", s.h(s.startHandoff))
	m.Handle("POST "+p+"/auth/handoff/exchange", s.h(s.exchangeHandoff))
	m.Handle("POST "+p+"/auth/verify/request", s.h(s.requestVerification))
	m.Handle("POST "+p+"/auth/verify/confirm", s.h(s.confirmVerification))
	m.Handle("POST "+p+"/auth/password-reset/request", s.h(s.requestPasswordReset))
	m.Handle("POST "+p+"/auth/password-reset/confirm", s.h(s.confirmPasswordReset))

	// users
	m.Handle("GET "+p+"/agents/program", s.h(s.agentProgram))
	m.Handle("POST "+p+"/agents/apply", s.h(s.applyAgent))
	m.Handle("GET "+p+"/agents/me", s.h(s.myAgent))
	m.Handle("GET "+p+"/agents/me/dashboard", s.h(s.agentDashboard))
	m.Handle("GET "+p+"/notifications", s.h(s.myNotifications))
	m.Handle("POST "+p+"/notifications/read", s.h(s.readNotifications))
	m.Handle("GET "+p+"/admin/agents", s.h(s.adminAgents))
	m.Handle("PUT "+p+"/admin/agents/{user_id}", s.h(s.adminSetAgent))
	m.Handle("PUT "+p+"/admin/agents/{user_id}/areas", s.h(s.adminSetAgentAreas))
	m.Handle("GET "+p+"/admin/agents/coverage", s.h(s.adminCoverage))
	m.Handle("GET "+p+"/agents/me/visits", s.h(s.agentVisits))
	m.Handle("POST "+p+"/admin/agents/{user_id}/paid", s.h(s.adminPayAgent))
	m.Handle("GET "+p+"/admin/agent-earnings", s.h(s.adminAgentEarnings))
	m.Handle("GET "+p+"/admin/agent-settings", s.h(s.adminAgentSettings))
	m.Handle("PUT "+p+"/admin/agent-settings", s.h(s.adminSaveAgentSettings))
	m.Handle("GET "+p+"/admin/countries", s.h(s.adminCountries))
	m.Handle("PUT "+p+"/admin/countries", s.h(s.adminSaveCountries))
	m.Handle("POST "+p+"/push-tokens", s.h(s.registerPushToken))
	m.Handle("POST "+p+"/push-tokens/remove", s.h(s.removePushToken))
	m.Handle("GET "+p+"/users/me", s.h(s.readMe))
	m.Handle("PATCH "+p+"/users/me", s.h(s.updateMe))
	m.Handle("DELETE "+p+"/users/me", s.h(s.deleteMe))
	m.Handle("POST "+p+"/users/me/avatar", s.h(s.uploadMyAvatar))
	m.Handle("DELETE "+p+"/users/me/avatar", s.h(s.deleteMyAvatar))
	m.Handle("GET "+p+"/users", s.h(s.listUsers))
	m.Handle("GET "+p+"/users/{user_id}", s.h(s.getUserDetail))
	m.Handle("PATCH "+p+"/users/{user_id}/admin", s.h(s.setAdmin))
	m.Handle("POST "+p+"/admin/users/{user_id}/verify-email", s.h(s.adminVerifyEmail))
	m.Handle("GET "+p+"/admin/me", s.h(s.adminMe))
	m.Handle("POST "+p+"/admin/session", s.h(s.adminOpenSession))
	m.Handle("POST "+p+"/admin/session/logout", s.h(s.adminCloseSession))
	m.Handle("GET "+p+"/admin/sessions", s.h(s.adminMySessions))
	m.Handle("POST "+p+"/admin/sessions/logout-all", s.h(s.adminLogoutEverywhere))
	m.Handle("GET "+p+"/admin/staff/{user_id}/sessions", s.h(s.adminStaffSessions))
	m.Handle("POST "+p+"/admin/staff/{user_id}/logout-all", s.h(s.adminLogoutStaff))
	m.Handle("GET "+p+"/admin/staff", s.h(s.adminListStaff))
	m.Handle("POST "+p+"/admin/ai/image", s.h(s.adminGenerateImage))
	m.Handle("GET "+p+"/admin/ideas", s.h(s.adminIdeas))
	m.Handle("POST "+p+"/admin/ideas", s.h(s.adminAddIdea))
	m.Handle("PATCH "+p+"/admin/ideas/{id}", s.h(s.adminUpdateIdea))
	m.Handle("DELETE "+p+"/admin/ideas/{id}", s.h(s.adminDeleteIdea))
	m.Handle("GET "+p+"/admin/payroll/staff", s.h(s.payrollStaff))
	m.Handle("PUT "+p+"/admin/payroll/staff/{user_id}", s.h(s.payrollSaveStaff))
	m.Handle("GET "+p+"/admin/payroll/runs", s.h(s.payrollRuns))
	m.Handle("POST "+p+"/admin/payroll/runs", s.h(s.payrollCreateRun))
	m.Handle("GET "+p+"/admin/payroll/runs/{run_id}", s.h(s.payrollRun))
	m.Handle("PATCH "+p+"/admin/payroll/payslips/{slip_id}", s.h(s.payrollAdjust))
	m.Handle("POST "+p+"/admin/payroll/payslips/{slip_id}/paid", s.h(s.payrollPaid))
	m.Handle("GET "+p+"/admin/payroll/partners", s.h(s.payrollPartners))
	m.Handle("PUT "+p+"/admin/staff/{user_id}", s.h(s.adminSetStaffRole))
	m.Handle("GET "+p+"/admin/audit", s.h(s.adminStaffAudit))
	m.Handle("PATCH "+p+"/users/{user_id}/suspend", s.h(s.setSuspended))

	// listings
	m.Handle("GET "+p+"/listings", s.h(s.listListings))
	m.Handle("POST "+p+"/listings", s.h(s.createListing))
	m.Handle("GET "+p+"/listings/mine", s.h(s.listMyListings))
	m.Handle("GET "+p+"/listings/{listing_id}", s.h(s.getListing))
	m.Handle("PATCH "+p+"/listings/{listing_id}", s.h(s.updateListing))
	m.Handle("GET "+p+"/listings/{listing_id}/reviews", s.h(s.listReviews))
	m.Handle("PUT "+p+"/listings/{listing_id}/reviews", s.h(s.saveReview))
	m.Handle("DELETE "+p+"/reviews/{review_id}", s.h(s.deleteReview))
	m.Handle("DELETE "+p+"/listings/{listing_id}", s.h(s.deleteListing))
	m.Handle("PATCH "+p+"/listings/{listing_id}/verified", s.h(s.setListingVerified))
	m.Handle("PUT "+p+"/admin/listings/{listing_id}/boost", s.h(s.adminBoostListing))
	m.Handle("PUT "+p+"/listings/{listing_id}/checklist", s.h(s.putChecklist))
	m.Handle("GET "+p+"/campuses", s.h(s.listCampuses))
	m.Handle("GET "+p+"/campuses/{slug}", s.h(s.getCampus))
	m.Handle("GET "+p+"/admin/campuses", s.h(s.adminListCampuses))
	m.Handle("GET "+p+"/admin/campus-growth", s.h(s.adminCampusGrowth))
	m.Handle("PUT "+p+"/admin/campuses/{slug}", s.h(s.adminSaveCampus))
	m.Handle("DELETE "+p+"/admin/campuses/{slug}", s.h(s.adminDeleteCampus))
	m.Handle("POST "+p+"/verifier/boosts/{listing_id}", s.h(s.usePerkBoost))
	m.Handle("GET "+p+"/team", s.h(s.getTeam))
	m.Handle("DELETE "+p+"/team", s.h(s.leaveTeam))
	m.Handle("POST "+p+"/team/invites", s.h(s.inviteToTeam))
	m.Handle("POST "+p+"/team/invites/{team_id}/accept", s.h(s.acceptTeamInvite))
	m.Handle("DELETE "+p+"/team/invites/{team_id}", s.h(s.declineTeamInvite))
	m.Handle("DELETE "+p+"/team/members/{user_id}", s.h(s.withdrawTeamInvite))
	m.Handle("PUT "+p+"/team/homes/{listing_id}", s.h(s.teamHome))
	m.Handle("DELETE "+p+"/team/homes/{listing_id}", s.h(s.teamHome))
	m.Handle("GET "+p+"/stories", s.h(s.listStories))
	m.Handle("POST "+p+"/stories", s.h(s.createStory))
	m.Handle("GET "+p+"/admin/stories", s.h(s.adminStories))
	m.Handle("PATCH "+p+"/admin/stories/{story_id}", s.h(s.adminDecideStory))
	m.Handle("DELETE "+p+"/admin/stories/{story_id}", s.h(s.adminDeleteStory))
	m.Handle("GET "+p+"/referrals/mine", s.h(s.myReferrals))
	m.Handle("GET "+p+"/referrals/me", s.h(s.myInvite))
	m.Handle("GET "+p+"/admin/friend-reward", s.h(s.adminGetFriendReward))
	m.Handle("PUT "+p+"/admin/friend-reward", s.h(s.adminSaveFriendReward))
	m.Handle("GET "+p+"/admin/referrals", s.h(s.adminListReferrals))
	m.Handle("GET "+p+"/marketer/me", s.h(s.marketerMe))
	m.Handle("POST "+p+"/marketer/entries", s.h(s.addMarketerEntry))
	m.Handle("DELETE "+p+"/marketer/entries/{entry_id}", s.h(s.deleteMyMarketerEntry))
	m.Handle("PATCH "+p+"/marketer/tasks/{task_id}", s.h(s.updateMyMarketerTask))
	m.Handle("GET "+p+"/admin/marketers", s.h(s.adminListMarketers))
	m.Handle("PUT "+p+"/admin/marketers", s.h(s.adminSaveMarketer))
	m.Handle("DELETE "+p+"/admin/marketers/{user_id}", s.h(s.adminRemoveMarketer))
	m.Handle("PUT "+p+"/admin/marketers/{user_id}/targets/{month}", s.h(s.adminSaveMarketerTargets))
	m.Handle("POST "+p+"/admin/marketers/{user_id}/tasks", s.h(s.adminAddMarketerTask))
	m.Handle("DELETE "+p+"/admin/marketer-tasks/{task_id}", s.h(s.adminDeleteMarketerTask))
	m.Handle("DELETE "+p+"/admin/marketer-entries/{entry_id}", s.h(s.adminDeleteMarketerEntry))
	m.Handle("PUT "+p+"/admin/referrals/{code}", s.h(s.adminSaveReferral))
	m.Handle("GET "+p+"/scam-alerts", s.h(s.listScamAlerts))
	m.Handle("POST "+p+"/scam-alerts", s.h(s.createScamAlert))
	m.Handle("GET "+p+"/scam-alerts/mine", s.h(s.myScamAlerts))
	m.Handle("GET "+p+"/admin/scam-alerts", s.h(s.adminScamAlerts))
	m.Handle("PATCH "+p+"/admin/scam-alerts/{alert_id}", s.h(s.adminDecideScamAlert))
	m.Handle("GET "+p+"/market", s.h(s.listMarket))
	m.Handle("POST "+p+"/market", s.h(s.createMarketItem))
	m.Handle("GET "+p+"/market/mine", s.h(s.myMarketItems))
	m.Handle("GET "+p+"/market/{item_id}", s.h(s.getMarketItem))
	m.Handle("PATCH "+p+"/market/{item_id}", s.h(s.updateMarketItem))
	m.Handle("DELETE "+p+"/market/{item_id}", s.h(s.deleteMarketItem))
	m.Handle("POST "+p+"/market/{item_id}/photos", s.h(s.uploadMarketPhoto))
	m.Handle("DELETE "+p+"/market/{item_id}/photos/{photo_id}", s.h(s.deleteMarketPhoto))
	m.Handle("POST "+p+"/market/{item_id}/orders", s.h(s.createOrder))
	m.Handle("GET "+p+"/orders", s.h(s.myOrders))
	m.Handle("GET "+p+"/orders/{order_id}", s.h(s.getOrder))
	m.Handle("POST "+p+"/orders/{order_id}/handed-over", s.h(s.orderHandedOver))
	m.Handle("POST "+p+"/orders/{order_id}/confirm", s.h(s.orderConfirm))
	m.Handle("POST "+p+"/orders/{order_id}/dispute", s.h(s.orderDispute))
	m.Handle("POST "+p+"/orders/{order_id}/cancel", s.h(s.orderCancel))
	m.Handle("POST "+p+"/webhooks/paystack", s.h(s.paystackWebhook))
	m.Handle("POST "+p+"/bookings/{booking_id}/deposit", s.h(s.createDeposit))
	m.Handle("GET "+p+"/deposits", s.h(s.myDeposits))
	m.Handle("GET "+p+"/deposits/{deposit_id}", s.h(s.getDeposit))
	m.Handle("POST "+p+"/deposits/{deposit_id}/confirm", s.h(s.depositConfirm))
	m.Handle("POST "+p+"/deposits/{deposit_id}/dispute", s.h(s.depositDispute))
	m.Handle("POST "+p+"/deposits/{deposit_id}/cancel", s.h(s.depositCancel))
	m.Handle("GET "+p+"/admin/deposits", s.h(s.adminDeposits))
	m.Handle("POST "+p+"/admin/deposits/{deposit_id}/resolve", s.h(s.adminResolveDeposit))
	m.Handle("GET "+p+"/admin/deposit-payouts", s.h(s.adminDepositPayouts))
	m.Handle("POST "+p+"/admin/deposits/{deposit_id}/payout-paid", s.h(s.adminDepositPayoutPaid))
	m.Handle("GET "+p+"/payout-account", s.h(s.myPayoutAccount))
	m.Handle("PUT "+p+"/payout-account", s.h(s.savePayoutAccount))
	m.Handle("GET "+p+"/admin/orders", s.h(s.adminOrders))
	m.Handle("POST "+p+"/admin/orders/{order_id}/resolve", s.h(s.adminResolveOrder))
	m.Handle("GET "+p+"/admin/payouts", s.h(s.adminPayouts))
	m.Handle("POST "+p+"/admin/orders/{order_id}/payout-paid", s.h(s.adminPayoutPaid))
	m.Handle("GET "+p+"/vendors", s.h(s.listVendors))
	m.Handle("POST "+p+"/vendors", s.h(s.createVendor))
	m.Handle("GET "+p+"/vendors/mine", s.h(s.myVendors))
	m.Handle("GET "+p+"/admin/vendors", s.h(s.adminListVendors))
	m.Handle("PATCH "+p+"/admin/vendors/{vendor_id}/review", s.h(s.adminReviewVendor))
	m.Handle("PUT "+p+"/admin/vendors/{vendor_id}/featured", s.h(s.adminFeatureVendor))
	m.Handle("GET "+p+"/admin/demand", s.h(s.adminDemand))
	m.Handle("GET "+p+"/admin/reports/weekly", s.h(s.adminWeeklyReport))
	m.Handle("GET "+p+"/admin/counts", s.h(s.adminCounts))
	m.Handle("GET "+p+"/admin/notes", s.h(s.adminNotes))
	m.Handle("POST "+p+"/admin/notes", s.h(s.adminAddNote))
	m.Handle("DELETE "+p+"/admin/notes/{note_id}", s.h(s.adminDeleteNote))
	m.Handle("GET "+p+"/admin/templates", s.h(s.adminTemplates))
	m.Handle("POST "+p+"/admin/templates", s.h(s.adminAddTemplate))
	m.Handle("DELETE "+p+"/admin/templates/{template_id}", s.h(s.adminDeleteTemplate))
	m.Handle("GET "+p+"/verifier/me", s.h(s.verifierMe))
	m.Handle("GET "+p+"/verifier/queue", s.h(s.verifierQueue))
	m.Handle("GET "+p+"/admin/verifiers", s.h(s.adminListVerifiers))
	m.Handle("PUT "+p+"/admin/verifiers/{user_id}", s.h(s.adminSetVerifier))
	m.Handle("DELETE "+p+"/admin/verifiers/{user_id}", s.h(s.adminRemoveVerifier))
	m.Handle("GET "+p+"/landlord/verification", s.h(s.myLandlordVerification))
	m.Handle("POST "+p+"/landlord/verification", s.h(s.submitLandlordVerification))
	m.Handle("GET "+p+"/student/verification", s.h(s.myStudentVerification))
	m.Handle("POST "+p+"/student/verification", s.h(s.submitStudentVerification))
	m.Handle("GET "+p+"/admin/student-verifications", s.h(s.adminStudentVerifications))
	m.Handle("PATCH "+p+"/admin/student-verifications/{user_id}", s.h(s.adminDecideStudentVerification))
	m.Handle("GET "+p+"/admin/landlord-verifications", s.h(s.adminLandlordVerifications))
	m.Handle("PATCH "+p+"/admin/landlord-verifications/{user_id}", s.h(s.adminDecideLandlordVerification))
	m.Handle("GET "+p+"/admin/listings", s.h(s.adminListListings))
	m.Handle("GET "+p+"/admin/listings/all", s.h(s.adminAllListings))
	m.Handle("PATCH "+p+"/admin/listings/{listing_id}/hidden", s.h(s.adminSetListingHidden))
	m.Handle("PATCH "+p+"/admin/listings/{listing_id}/review", s.h(s.adminReviewListing))
	m.Handle("POST "+p+"/listings/{listing_id}/photos", s.h(s.uploadListingPhoto))
	m.Handle("DELETE "+p+"/listings/{listing_id}/photos/{photo_id}", s.h(s.deleteListingPhoto))
	m.Handle("POST "+p+"/listings/{listing_id}/video", s.h(s.uploadListingVideo))
	m.Handle("DELETE "+p+"/listings/{listing_id}/video", s.h(s.deleteListingVideo))

	// AI concierge (OpenRouter)
	m.Handle("POST "+p+"/concierge/chat", s.h(s.conciergeChat))
	m.Handle("POST "+p+"/support/chat", s.h(s.supportChat))
	m.Handle("POST "+p+"/admin/ai/weekly-posts", s.h(s.adminWeeklyPosts))
	m.Handle("GET "+p+"/admin/ai/campaigns", s.h(s.adminCampaigns))
	m.Handle("POST "+p+"/admin/ai/campaign-posts", s.h(s.adminCampaignPosts))
	m.Handle("GET "+p+"/earn-info", s.h(s.earnInfo))
	m.Handle("POST "+p+"/visit", s.h(s.visit))
	m.Handle("GET "+p+"/admin/email/campaigns", s.h(s.adminEmailCampaigns))
	m.Handle("POST "+p+"/admin/email/draft", s.h(s.adminEmailDraft))
	m.Handle("POST "+p+"/admin/email/campaigns", s.h(s.adminSaveEmailCampaign))
	m.Handle("PUT "+p+"/admin/email/campaigns/{id}", s.h(s.adminSaveEmailCampaign))
	m.Handle("DELETE "+p+"/admin/email/campaigns/{id}", s.h(s.adminDeleteEmailCampaign))
	m.Handle("POST "+p+"/admin/email/campaigns/{id}/test", s.h(s.adminTestEmailCampaign))
	m.Handle("POST "+p+"/admin/email/campaigns/{id}/send", s.h(s.adminSendEmailCampaign))
	m.Handle("POST "+p+"/admin/email/campaigns/{id}/cancel", s.h(s.adminCancelEmailCampaign))
	m.Handle("GET "+p+"/unsubscribe", s.h(s.unsubscribe))
	m.Handle("POST "+p+"/unsubscribe", s.h(s.unsubscribe))
	m.Handle("GET "+p+"/admin/marketing/visitors", s.h(s.adminVisitors))
	m.Handle("POST "+p+"/admin/ai/image-prompt", s.h(s.adminImagePrompt))

	// admin AI (advisory only)
	m.Handle("POST "+p+"/admin/ai/review-report", s.h(s.adminReviewReport))
	m.Handle("POST "+p+"/admin/ai/chat", s.h(s.adminChat))
	m.Handle("POST "+p+"/admin/ai/marketing", s.h(s.adminMarketingAdvice))
	m.Handle("POST "+p+"/admin/ai/marketing/jobs", s.h(s.startMarketingAdvice))
	m.Handle("GET "+p+"/admin/ai/marketing/jobs/{id}", s.h(s.marketingAdviceJob))
	m.Handle("POST "+p+"/admin/ai/listing-check", s.h(s.adminAIListingCheck))
	m.Handle("POST "+p+"/admin/ai/listing-extract", s.h(s.adminAIListingExtract))
	m.Handle("POST "+p+"/admin/listings/onboard", s.h(s.adminOnboardListing))
	m.Handle("POST "+p+"/ai/listing-writer", s.h(s.aiListingWriter))
	m.Handle("POST "+p+"/ai/write", s.h(s.aiWrite))
	m.Handle("POST "+p+"/ai/roommate-match", s.h(s.aiRoommateMatch))
	m.Handle("POST "+p+"/admin/ai/story-check", s.h(s.adminAIStoryCheck))
	m.Handle("POST "+p+"/admin/ai/report-reply", s.h(s.adminAIReportReply))
	m.Handle("POST "+p+"/marketer/ai/posts", s.h(s.marketerAIPosts))
	m.Handle("GET "+p+"/admin/marketing/summary", s.h(s.adminMarketingSummary))
	m.Handle("GET "+p+"/admin/marketing/targets", s.h(s.adminMarketingTargets))
	m.Handle("PUT "+p+"/admin/marketing/targets", s.h(s.adminSaveMarketingTargets))

	// user listing rewards: any user gets paid when Cribby confirms their posted home
	m.Handle("GET "+p+"/admin/user-listing-reward", s.h(s.adminGetUserListingReward))
	m.Handle("PUT "+p+"/admin/user-listing-reward", s.h(s.adminSaveUserListingReward))
	m.Handle("GET "+p+"/admin/user-listing-earnings", s.h(s.adminListUserEarnings))
	m.Handle("POST "+p+"/admin/user-listing-earnings/{id}/paid", s.h(s.adminPayUserEarning))

	// schools
	m.Handle("GET "+p+"/schools", s.h(s.listSchools))
	m.Handle("GET "+p+"/countries", s.h(s.listCountries))
	m.Handle("GET "+p+"/schools/{school_id}", s.h(s.getSchool))

	// google maps (open to guests, rate-limited per user or per IP: Google bills per call)
	m.Handle("GET "+p+"/maps/status", s.h(s.mapsStatus))
	m.Handle("GET "+p+"/maps/route", s.h(s.mapsRoute))
	m.Handle("GET "+p+"/maps/places/nearby", s.h(s.mapsNearby))
	m.Handle("GET "+p+"/maps/places/search", s.h(s.mapsSearch))
	m.Handle("GET "+p+"/maps/geocode/reverse", s.h(s.mapsReverseGeocode))
	m.Handle("GET "+p+"/maps/places/photo", s.h(s.mapsPhoto))
	m.Handle("GET "+p+"/maps/places/{place_id}", s.h(s.mapsPlaceDetails))

	// places
	m.Handle("GET "+p+"/places", s.h(s.listPlaces))
	m.Handle("POST "+p+"/places", s.h(s.createPlace))
	m.Handle("GET "+p+"/places/{place_id}", s.h(s.getPlace))
	m.Handle("DELETE "+p+"/places/{place_id}", s.h(s.deletePlace))

	// landlord tools: the signed-in user's own listings' chats and booking requests
	m.Handle("GET "+p+"/saved-searches", s.h(s.listSavedSearches))
	m.Handle("POST "+p+"/saved-searches", s.h(s.createSavedSearch))
	m.Handle("DELETE "+p+"/saved-searches/{search_id}", s.h(s.deleteSavedSearch))
	m.Handle("GET "+p+"/owner/summary", s.h(s.ownerSummary))
	m.Handle("GET "+p+"/owner/dashboard", s.h(s.ownerDashboard))
	m.Handle("GET "+p+"/owner/conversations", s.h(s.ownerConversations))
	m.Handle("GET "+p+"/owner/conversations/{conversation_id}", s.h(s.ownerConversation))
	m.Handle("POST "+p+"/owner/conversations/{conversation_id}/messages", s.h(s.ownerReply))
	m.Handle("GET "+p+"/owner/bookings", s.h(s.ownerBookings))

	// bookings ("/pending" is a literal, so it wins over "/{booking_id}")
	m.Handle("GET "+p+"/bookings", s.h(s.listMyBookings))
	m.Handle("POST "+p+"/bookings", s.h(s.createBooking))
	m.Handle("GET "+p+"/bookings/pending", s.h(s.listPendingBookings))
	m.Handle("GET "+p+"/bookings/{booking_id}", s.h(s.getBooking))
	m.Handle("PATCH "+p+"/bookings/{booking_id}", s.h(s.decideBooking))
	m.Handle("PATCH "+p+"/bookings/{booking_id}/cancel", s.h(s.cancelBooking))

	// roommates
	m.Handle("GET "+p+"/roommates", s.h(s.listRoommates))
	m.Handle("POST "+p+"/roommates", s.h(s.createRoommateProfile))
	m.Handle("GET "+p+"/roommates/me", s.h(s.getMyRoommateProfile))
	m.Handle("PATCH "+p+"/roommates/me", s.h(s.updateMyRoommateProfile))
	m.Handle("POST "+p+"/roommates/me/banner", s.h(s.uploadMyRoommateBanner))
	m.Handle("DELETE "+p+"/roommates/me/banner", s.h(s.deleteMyRoommateBanner))
	m.Handle("GET "+p+"/roommates/{roommate_id}", s.h(s.getRoommate))

	// favorites
	m.Handle("GET "+p+"/favorites", s.h(s.listFavorites))
	m.Handle("PUT "+p+"/favorites/{listing_id}", s.h(s.addFavorite))
	m.Handle("DELETE "+p+"/favorites/{listing_id}", s.h(s.removeFavorite))

	// conversations
	m.Handle("GET "+p+"/conversations", s.h(s.listConversations))
	m.Handle("POST "+p+"/conversations", s.h(s.startConversation))
	m.Handle("GET "+p+"/conversations/{conversation_id}", s.h(s.getConversation))
	m.Handle("POST "+p+"/conversations/{conversation_id}/messages", s.h(s.sendMessage))

	// reports & blocks
	m.Handle("POST "+p+"/reports", s.h(s.createReport))
	m.Handle("GET "+p+"/reports", s.h(s.listReports))
	m.Handle("PATCH "+p+"/reports/{report_id}", s.h(s.updateReport))
	m.Handle("GET "+p+"/blocks", s.h(s.listBlocks))
	m.Handle("POST "+p+"/blocks", s.h(s.createBlock))
	m.Handle("DELETE "+p+"/blocks/{blocked_user_id}", s.h(s.deleteBlock))

	// Catch-all: FastAPI answers 405 when the path exists for another method, else 404.
	m.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if allow := s.allowedMethods(r); len(allow) > 0 {
			w.Header().Set("Allow", strings.Join(allow, ", "))
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"detail": "Method Not Allowed"})
			return
		}
		writeJSON(w, http.StatusNotFound, map[string]string{"detail": "Not Found"})
	})
}

// allowedMethods lists the methods that have a real route for r's path.
func (s *Server) allowedMethods(r *http.Request) []string {
	var allow []string
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		probe := r.Clone(r.Context())
		probe.Method = method
		if _, pattern := s.mux.Handler(probe); pattern != "" && pattern != "/" {
			allow = append(allow, method)
		}
	}
	return allow
}

// ---- auth dependencies ----

var errNotAuthenticated = &APIError{
	Status: http.StatusUnauthorized, Detail: "Not authenticated",
	Header: http.Header{"Www-Authenticate": {"Bearer"}},
}

var errBadCredentials = &APIError{
	Status: http.StatusUnauthorized, Detail: "Could not validate credentials",
	Header: http.Header{"Www-Authenticate": {"Bearer"}},
}

// currentUser resolves the bearer token to a user (FastAPI's get_current_user).
func (s *Server) currentUser(r *http.Request) (*model.User, error) {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	token = strings.TrimSpace(token)
	if !strings.EqualFold(scheme, "bearer") || token == "" {
		return nil, errNotAuthenticated
	}
	email, ok := security.DecodeAccessToken(s.cfg.SecretKey, token)
	if !ok {
		return nil, errBadCredentials
	}
	user, err := store.UserByEmail(r.Context(), s.DB.Executor, email)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, errBadCredentials
	}
	if user.IsSuspended {
		// Cuts off an already-issued token immediately — suspending someone
		// mid-session shouldn't wait for their token to expire.
		return nil, httpErr(http.StatusForbidden, "Your account has been suspended")
	}
	if err := store.TouchActive(r.Context(), s.DB.Executor, user); err != nil {
		s.log.Warn("recording activity failed", "err", err) // never fail a request over this
	}
	return user, nil
}

func (s *Server) currentAdmin(r *http.Request) (*model.User, error) {
	user, err := s.currentUser(r)
	if err != nil {
		return nil, err
	}
	if roleOf(user) == nil {
		return nil, httpErr(http.StatusForbidden, "Admin access required")
	}
	if err := s.checkStaffSession(r, user); err != nil {
		return nil, err
	}
	need, mapped := routePerms[s.routeKey(r)]
	if !mapped {
		need = PermStaff // a route nobody has assigned yet is owner-only
	}
	if !can(user, need) {
		return nil, httpErr(http.StatusForbidden, "Your staff role doesn't allow this")
	}
	if slot, ok := r.Context().Value(auditKey{}).(*auditSlot); ok {
		slot.staff = user
	}
	return user, nil
}

func (s *Server) newToken(subject string) (string, error) {
	return security.CreateAccessToken(s.cfg.SecretKey, subject,
		time.Duration(s.cfg.AccessTokenExpireMinutes)*time.Minute)
}

// ---- middleware ----

// Testing the Expo web build from a physical phone means the frontend is loaded
// from the dev machine's LAN IP, which changes across networks — so any
// private-network origin is allowed. Only affects local dev origins.
var privateNetOrigin = regexp.MustCompile(`^http://(192\.168|10\.\d{1,3}|172\.(1[6-9]|2\d|3[01]))\.\d{1,3}\.\d{1,3}:\d+$`)

func (s *Server) cors(next http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, o := range s.cfg.BackendCORSOrigins {
		allowed[o] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		origin := r.Header.Get("Origin")
		isPreflight := r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != ""

		// Responses vary by Origin, so shared caches must be told — even for
		// requests without one.
		if isPreflight && origin != "" {
			h.Set("Vary", "Origin, Access-Control-Request-Method, Access-Control-Request-Headers, Access-Control-Request-Private-Network")
		} else {
			h.Add("Vary", "Origin")
		}
		if origin == "" {
			next.ServeHTTP(w, r)
			return
		}

		ok := allowed[origin] || privateNetOrigin.MatchString(origin)
		h.Set("Access-Control-Allow-Credentials", "true")
		if ok {
			h.Set("Access-Control-Allow-Origin", origin)
		}
		if isPreflight {
			h.Set("Access-Control-Allow-Methods", "DELETE, GET, HEAD, OPTIONS, PATCH, POST, PUT")
			h.Set("Access-Control-Max-Age", "600")
			if reqHeaders := r.Header.Get("Access-Control-Request-Headers"); reqHeaders != "" {
				h.Set("Access-Control-Allow-Headers", reqHeaders)
			}
			h.Set("Content-Type", "text/plain; charset=utf-8")
			if !ok {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte("Disallowed CORS origin"))
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("OK"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (s *Server) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.log.Info("request", "method", r.Method, "path", r.URL.Path, "status", rec.status,
			"ms", time.Since(start).Milliseconds())
	})
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil && rec != http.ErrAbortHandler {
				s.log.Error("panic", "method", r.Method, "path", r.URL.Path, "panic", fmt.Sprint(rec))
				writeJSON(w, http.StatusInternalServerError, map[string]any{"detail": "Internal Server Error"})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// ---- small helpers shared by handlers ----

// uploadImage enforces the storage rules in the original order — configured
// (503), then type/size (400) — and uploads the photo.
func (s *Server) uploadImage(ctx context.Context, up *upload, folder, transformation string) (storage.Uploaded, error) {
	if !s.photos.Configured() {
		return storage.Uploaded{}, httpErr(http.StatusServiceUnavailable, "Photo storage is not configured on this environment")
	}
	data, err := up.readImage()
	if err != nil {
		return storage.Uploaded{}, err
	}
	out, err := s.photos.Upload(ctx, data, "", folder, transformation)
	if err != nil {
		s.log.Error("photo upload failed", "err", err)
		return storage.Uploaded{}, httpErr(http.StatusBadGateway, "Couldn't upload photo — try again")
	}
	return out, nil
}

// destroyQuietly removes a replaced asset after the DB change is committed;
// a failure leaves an orphaned image, which is not worth failing the request.
func (s *Server) destroyQuietly(ctx context.Context, publicID *string) {
	if publicID == nil || *publicID == "" || !s.photos.Configured() {
		return
	}
	if err := s.photos.Destroy(ctx, *publicID); err != nil {
		s.log.Warn("failed to delete old asset", "public_id", *publicID, "err", err)
	}
}
