package api

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"campus-backend/internal/model"
	"campus-backend/internal/store"
)

// Staff access works by role. Each role is a fixed set of permissions, and every staff route
// needs exactly one permission. A staff route missing from routePerms is owner-only, so a new
// route is locked until someone decides who may use it.

type perm string

const (
	PermOverview        perm = "overview"         // dashboard home, demand, campus growth, AI assistant
	PermUsersView       perm = "users.view"       // user list and profiles
	PermUsersManage     perm = "users.manage"     // suspend, student and landlord ID checks
	PermListings        perm = "listings"         // review, boost and edit homes and places
	PermModeration      perm = "moderation"       // reports, scam alerts, success stories
	PermVendors         perm = "vendors"          // marketplace vendors
	PermMarketingView   perm = "marketing.view"   // funnel, AI advisor, referral codes, marketers, ambassadors
	PermMarketingManage perm = "marketing.manage" // change referral codes, campuses, marketers, ambassadors
	PermFinanceView     perm = "finance.view"     // orders, deposits and payouts
	PermFinanceManage   perm = "finance.manage"   // mark payouts sent, settle disputes
	PermDelete          perm = "data.delete"      // permanently erase users, homes, bookings, vendors, alerts
	PermSystem          perm = "system"           // app error reports
	PermAudit           perm = "audit.view"       // the staff activity log
	PermStaff           perm = "staff.manage"     // give, change or remove staff roles
	PermPayroll         perm = "payroll"          // staff salaries and pay runs: owner only
	PermIdeas           perm = "ideas"            // the ideas list: owner only
	PermOnboard         perm = "listings.onboard" // quick onboarding from a shared message: owner and admin only
)

var allPerms = []perm{PermOverview, PermUsersView, PermUsersManage, PermListings, PermModeration, PermVendors,
	PermMarketingView, PermMarketingManage, PermFinanceView, PermFinanceManage, PermDelete, PermSystem, PermAudit, PermStaff, PermPayroll, PermIdeas, PermOnboard}

type staffRole struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	perms       []perm
}

// staffRoles is ordered from most to least access; the dashboard lists them in this order.
var staffRoles = []staffRole{
	{"owner", "Owner", "Everything, including adding and removing staff.", allPerms},
	{"admin", "Admin", "Runs the whole business day to day. Everything except managing staff.",
		without(without(without(allPerms, PermStaff), PermPayroll), PermIdeas)},
	{"moderator", "Moderator", "Reviews homes, checks IDs, handles reports, scam alerts, stories and vendors.",
		[]perm{PermOverview, PermUsersView, PermUsersManage, PermListings, PermModeration, PermVendors}},
	{"support", "Support", "Helps users: sees profiles and handles reports. Can't change accounts or money.",
		[]perm{PermOverview, PermUsersView, PermModeration}},
	{"marketing", "Marketing", "Growth: funnel, AI advisor, referral codes, campuses, marketers and ambassadors. No user data.",
		[]perm{PermOverview, PermMarketingView, PermMarketingManage}},
	{"finance", "Finance", "Orders, deposits and payouts, and the users involved.",
		[]perm{PermOverview, PermUsersView, PermFinanceView, PermFinanceManage}},
	{"viewer", "Viewer", "Read-only: numbers, marketing and money reports. Can't change anything.",
		[]perm{PermOverview, PermMarketingView, PermFinanceView}},
}

func without(ps []perm, drop perm) []perm {
	return slices.DeleteFunc(slices.Clone(ps), func(p perm) bool { return p == drop })
}

func findRole(key string) *staffRole {
	for i := range staffRoles {
		if staffRoles[i].Key == key {
			return &staffRoles[i]
		}
	}
	return nil
}

// roleOf is the person's staff role, or nil if they are not staff. An admin from before roles
// existed has no role saved and counts as owner (migration 034 saves it for existing admins).
func roleOf(u *model.User) *staffRole {
	if u == nil || !u.IsAdmin {
		return nil
	}
	if u.StaffRole == nil || *u.StaffRole == "" {
		return findRole("owner")
	}
	return findRole(*u.StaffRole)
}

// can reports whether the person holds the permission. Non-staff never do.
func can(u *model.User, p perm) bool {
	r := roleOf(u)
	return r != nil && slices.Contains(r.perms, p)
}

// routePerms maps each staff route ("METHOD /path", without the API prefix) to the permission it needs.
var routePerms = map[string]perm{
	"POST /admin/ai/chat":                            PermOverview,
	"GET /admin/campus-growth":                       PermOverview,
	"GET /admin/demand":                              PermOverview,
	"GET /admin/reports/weekly":                      PermOverview,
	"GET /admin/counts":                              PermOverview,
	"GET /admin/agents":                              PermMarketingView,
	"PUT /admin/agents/{user_id}":                    PermMarketingManage,
	"PUT /admin/agents/{user_id}/areas":              PermMarketingManage,
	"GET /admin/agents/coverage":                     PermMarketingView,
	"POST /admin/agents/{user_id}/paid":              PermFinanceManage,
	"GET /admin/email/campaigns":                     PermMarketingView,
	"POST /admin/email/draft":                        PermMarketingView,
	"POST /admin/email/campaigns":                    PermMarketingManage,
	"PUT /admin/email/campaigns/{id}":                PermMarketingManage,
	"DELETE /admin/email/campaigns/{id}":             PermMarketingManage,
	"POST /admin/email/campaigns/{id}/test":          PermMarketingManage,
	"POST /admin/email/campaigns/{id}/send":          PermMarketingManage,
	"POST /admin/email/campaigns/{id}/cancel":        PermMarketingManage,
	"GET /admin/ideas":                               PermIdeas,
	"POST /admin/ideas":                              PermIdeas,
	"PATCH /admin/ideas/{id}":                        PermIdeas,
	"DELETE /admin/ideas/{id}":                       PermIdeas,
	"GET /admin/payroll/staff":                       PermPayroll,
	"PUT /admin/payroll/staff/{user_id}":             PermPayroll,
	"GET /admin/payroll/runs":                        PermPayroll,
	"POST /admin/payroll/runs":                       PermPayroll,
	"GET /admin/payroll/runs/{run_id}":               PermPayroll,
	"PATCH /admin/payroll/payslips/{slip_id}":        PermPayroll,
	"POST /admin/payroll/payslips/{slip_id}/paid":    PermPayroll,
	"GET /admin/payroll/partners":                    PermPayroll,
	"GET /admin/agent-earnings":                      PermFinanceView,
	"GET /admin/agent-settings":                      PermMarketingView,
	"PUT /admin/agent-settings":                      PermFinanceManage,
	"GET /admin/countries":                           PermMarketingView,
	"PUT /admin/countries":                           PermStaff,
	"GET /admin/notes":                               PermOverview,
	"POST /admin/notes":                              PermOverview,
	"DELETE /admin/notes/{note_id}":                  PermOverview,
	"GET /admin/templates":                           PermOverview,
	"POST /admin/templates":                          PermOverview,
	"DELETE /admin/templates/{template_id}":          PermOverview,
	"GET /admin/me":                                  PermOverview,
	"POST /admin/session":                            PermOverview, // opens the session itself; checks the sign-in, not a session
	"POST /admin/session/logout":                     PermOverview,
	"GET /admin/sessions":                            PermOverview,
	"POST /admin/sessions/logout-all":                PermOverview,
	"GET /admin/staff/{user_id}/sessions":            PermStaff,
	"POST /admin/staff/{user_id}/logout-all":         PermStaff,
	"POST /admin/ai/marketing":                       PermMarketingView,
	"POST /admin/ai/marketing/jobs":                  PermMarketingView,
	"GET /admin/ai/marketing/jobs/{id}":              PermMarketingView,
	"POST /admin/ai/weekly-posts":                    PermMarketingView,
	"GET /admin/marketing/visitors":                  PermMarketingView,
	"GET /admin/ai/campaigns":                        PermMarketingView,
	"POST /admin/ai/campaign-posts":                  PermMarketingView,
	"POST /admin/ai/image-prompt":                    PermMarketingView,
	"POST /admin/ai/image":                           PermMarketingView,
	"GET /admin/marketing/summary":                   PermMarketingView,
	"GET /admin/campuses":                            PermMarketingView,
	"PUT /admin/campuses/{slug}":                     PermMarketingManage,
	"DELETE /admin/campuses/{slug}":                  PermMarketingManage,
	"GET /admin/referrals":                           PermMarketingView,
	"PUT /admin/referrals/{code}":                    PermMarketingManage,
	"DELETE /admin/referrals/{code}":                 PermMarketingManage,
	"GET /admin/marketers":                           PermMarketingView,
	"PUT /admin/marketers":                           PermMarketingManage,
	"POST /admin/marketers/{user_id}/tasks":          PermMarketingManage,
	"DELETE /admin/marketer-tasks/{task_id}":         PermMarketingManage,
	"DELETE /admin/marketer-entries/{entry_id}":      PermMarketingManage,
	"DELETE /admin/marketers/{user_id}":              PermMarketingManage,
	"PUT /admin/marketers/{user_id}/targets/{month}": PermMarketingManage,
	"GET /admin/verifiers":                           PermMarketingView,
	"PUT /admin/verifiers/{user_id}":                 PermMarketingManage,
	"DELETE /admin/verifiers/{user_id}":              PermMarketingManage,

	"GET /users":           PermUsersView,
	"GET /users/{user_id}": PermUsersView,
	"POST /admin/users/{user_id}/verify-email":      PermUsersManage,
	"PATCH /users/{user_id}/suspend":                PermUsersManage,
	"GET /admin/student-verifications":              PermUsersManage, // ID photos: only those who decide on them
	"PATCH /admin/student-verifications/{user_id}":  PermUsersManage,
	"GET /admin/landlord-verifications":             PermUsersManage,
	"PATCH /admin/landlord-verifications/{user_id}": PermUsersManage,

	"GET /admin/marketing/targets": PermMarketingManage,
	"PUT /admin/marketing/targets": PermMarketingManage,

	"GET /admin/user-listing-reward":              PermListings,
	"GET /admin/friend-reward":                    PermListings,
	"PUT /admin/friend-reward":                    PermListings,
	"PUT /admin/user-listing-reward":              PermListings,
	"GET /admin/user-listing-earnings":            PermMarketingManage,
	"POST /admin/user-listing-earnings/{id}/paid": PermMarketingManage,

	"GET /admin/listings":                       PermListings,
	"GET /admin/listings/all":                   PermListings,
	"PATCH /admin/listings/{listing_id}/hidden": PermListings,
	"PATCH /admin/listings/{listing_id}/review": PermListings,
	"PUT /admin/listings/{listing_id}/boost":    PermListings,
	"GET /bookings/pending":                     PermListings,
	"POST /places":                              PermListings,
	"DELETE /places/{place_id}":                 PermListings,

	"GET /reports":                        PermModeration,
	"PATCH /reports/{report_id}":          PermModeration,
	"POST /admin/ai/listing-check":        PermListings,
	"POST /admin/ai/listing-extract":      PermOnboard,
	"POST /admin/listings/onboard":        PermOnboard,
	"POST /admin/ai/story-check":          PermModeration,
	"POST /admin/ai/report-reply":         PermModeration,
	"POST /admin/ai/review-report":        PermModeration,
	"GET /admin/scam-alerts":              PermModeration,
	"PATCH /admin/scam-alerts/{alert_id}": PermModeration,
	"DELETE /admin/stories/{story_id}":    PermModeration,
	"GET /admin/stories":                  PermModeration,
	"PATCH /admin/stories/{story_id}":     PermModeration,

	"GET /admin/vendors":                      PermVendors,
	"PATCH /admin/vendors/{vendor_id}/review": PermVendors,
	"PUT /admin/vendors/{vendor_id}/featured": PermVendors,

	"GET /admin/orders":                             PermFinanceView,
	"GET /admin/payouts":                            PermFinanceView,
	"GET /admin/deposits":                           PermFinanceView,
	"GET /admin/deposit-payouts":                    PermFinanceView,
	"POST /admin/orders/{order_id}/payout-paid":     PermFinanceManage,
	"POST /admin/orders/{order_id}/resolve":         PermFinanceManage,
	"POST /admin/deposits/{deposit_id}/payout-paid": PermFinanceManage,
	"POST /admin/deposits/{deposit_id}/resolve":     PermFinanceManage,

	"DELETE /admin/users/{user_id}":        PermDelete,
	"DELETE /admin/listings/{listing_id}":  PermDelete,
	"DELETE /admin/bookings/{booking_id}":  PermDelete,
	"DELETE /admin/vendors/{vendor_id}":    PermDelete,
	"DELETE /admin/scam-alerts/{alert_id}": PermDelete,

	"GET /admin/client-errors":               PermSystem,
	"PATCH /admin/client-errors/{error_id}":  PermSystem,
	"DELETE /admin/client-errors/{error_id}": PermSystem,

	"GET /admin/audit":             PermAudit,
	"GET /admin/staff":             PermStaff,
	"PUT /admin/staff/{user_id}":   PermStaff,
	"PATCH /users/{user_id}/admin": PermStaff,
}

// routeKey turns the matched mux pattern ("GET /api/v1/admin/orders") into a routePerms key.
func (s *Server) routeKey(r *http.Request) string {
	method, path, ok := strings.Cut(r.Pattern, " ")
	if !ok {
		return r.Method + " " + r.URL.Path
	}
	return method + " " + strings.TrimPrefix(path, s.cfg.APIV1Str)
}

// auditSlot is filled in by currentAdmin so h can record a successful staff change afterwards.
type auditSlot struct{ staff *model.User }

type auditKey struct{}

func withAuditSlot(r *http.Request) (*http.Request, *auditSlot) {
	slot := &auditSlot{}
	return r.WithContext(context.WithValue(r.Context(), auditKey{}, slot)), slot
}

// recordStaffAction writes one line to the staff activity log for a change a staff member made.
// Reads are not logged. A failure is logged, never shown to the user: the change already happened.
func (s *Server) recordStaffAction(r *http.Request, slot *auditSlot, status int) {
	if slot.staff == nil || r.Method == http.MethodGet || status >= 400 {
		return
	}
	role := "owner"
	if rr := roleOf(slot.staff); rr != nil {
		role = rr.Key
	}
	if err := store.AddStaffAudit(context.WithoutCancel(r.Context()), s.DB.Executor,
		slot.staff.ID, role, s.routeKey(r), r.URL.Path, status); err != nil {
		s.log.Warn("recording staff action failed", "err", err)
	}
}
