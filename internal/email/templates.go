package email

import (
	"bytes"
	"fmt"
	"html/template"
	"strconv"
	"strings"
	"time"
)

// Branded transactional emails. One shared layout in Cribby's look (paper background,
// ink outlines, hard offset "sticker" shadow, coral/violet/sunshine/mint accents) drives
// every email, so they all stay consistent. Built with email-client constraints in mind:
// table layout, inline styles only, no web fonts, no JavaScript, and a plain-text
// alternative for every message. All user-supplied text is HTML-escaped by html/template.

const (
	brandCoral    = "#FF6B4A"
	brandViolet   = "#7C5CFF"
	brandSunshine = "#FFC93C"
	brandMint     = "#3ECF8E"
	brandInk      = "#1A1A2E"

	logoURL      = "https://www.cribby.space/logo-mark.png"
	websiteURL   = "https://www.cribby.space"
	appStoreURL  = "https://apps.apple.com/app/id6805274354"
	playStoreURL = "https://play.google.com/store/apps/details?id=app.cribby.cribby"
	supportURL   = "https://www.cribby.space/support"
	privacyURL   = "https://www.cribby.space/privacy"
	adminURL     = "https://admin.cribby.space/bookings"
	inboxURL     = "https://www.cribby.space/dashboard/inbox"
	requestsURL  = "https://www.cribby.space/dashboard/requests"
	fontStack    = "'Baloo 2','Trebuchet MS','Segoe UI',Helvetica,Arial,sans-serif"
	bodyFontSet  = "'Plus Jakarta Sans','Segoe UI',Helvetica,Arial,sans-serif"
)

// Message is a ready-to-send email.
type Message struct {
	Subject string
	HTML    string
	Text    string
	// Headers are extra mail headers (List-Unsubscribe for marketing mail).
	Headers map[string]string
	// ReplyTo is where a reply goes when it should not go to the From address.
	ReplyTo string
}

type kv struct{ Label, Value string }

// view is everything the shared layout can show; empty fields are simply omitted.
type view struct {
	Subject   string
	Preheader string // the grey preview line shown next to the subject in inboxes
	Emoji     string
	Band      template.CSS // hero band colour
	Title     string
	Festive   string // a seasonal greeting shown in a ribbon on every email while a celebration is on
	Intro     string
	Paras     []string // more body paragraphs after Intro (marketing mail)
	Unsub     string   // marketing mail: the one-click unsubscribe link
	Code      []string // one entry per digit
	CodeNote  string   // e.g. "Expires in 30 minutes."
	Rows      []kv
	Callout   string // a highlighted note box
	Button    string
	ButtonURL string
	Outro     string
	Reason    string // footer: why they received this
	Logo      string
	Support   string
	Privacy   string
	Website   string
	AppStore  string // App Store link, shown as a badge in every email
	PlayStore string // Google Play link, shown as a badge in every email
	// styles shared by the template
	Coral, Violet, Sunshine, Mint, Ink template.CSS
	Font, BodyFont                     template.CSS
}

// now is the clock the seasonal ribbon reads; tests replace it.
var now = time.Now

// festiveGreeting is the season's greeting from 15 December to 5 January (West Africa Time), otherwise empty.
// It only adds a ribbon; the base design of every email stays the same the rest of the year.
func festiveGreeting(t time.Time) string {
	t = t.In(time.FixedZone("WAT", 3600))
	switch {
	case t.Month() == time.December && t.Day() >= 15:
		return "Merry Christmas and a Happy New Year from the Cribby team"
	case t.Month() == time.January && t.Day() <= 5:
		return "Happy New Year from the Cribby team"
	}
	return ""
}

func newView() view {
	return view{
		Festive: festiveGreeting(now()),
		Logo:    logoURL, Support: supportURL, Privacy: privacyURL, Website: websiteURL, AppStore: appStoreURL, PlayStore: playStoreURL,
		Coral: brandCoral, Violet: brandViolet, Sunshine: brandSunshine, Mint: brandMint, Ink: brandInk,
		Font: fontStack, BodyFont: bodyFontSet,
	}
}

var layout = template.Must(template.New("email").Parse(`<!DOCTYPE html>
<html lang="en" xmlns="http://www.w3.org/1999/xhtml">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="light only">
<meta name="supported-color-schemes" content="light only">
<title>{{.Subject}}</title>
</head>
<body style="margin:0;padding:0;background:#FFF9F2;-webkit-text-size-adjust:100%;">
<div style="display:none;max-height:0;overflow:hidden;opacity:0;color:#FFF9F2;font-size:1px;line-height:1px;">{{.Preheader}}&#8199;&#847;&#8199;&#847;&#8199;&#847;&#8199;&#847;&#8199;&#847;&#8199;&#847;</div>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="background:#FFF9F2;">
<tr><td align="center" style="padding:28px 14px 40px;">

  <!-- wordmark -->
  <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="max-width:560px;">
  <tr><td style="padding:0 4px 18px;">
    <table role="presentation" cellpadding="0" cellspacing="0" border="0"><tr>
      <td style="padding-right:10px;"><img src="{{.Logo}}" width="36" height="36" alt="" style="display:block;border:0;border-radius:10px;"></td>
      <td style="font-family:{{.Font}};font-size:26px;font-weight:800;color:{{.Coral}};letter-spacing:-0.5px;">Cribby</td>
    </tr></table>
  </td></tr>
  </table>

  <!-- card with hard offset shadow -->
  <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="max-width:560px;">
  <tr><td style="background:{{.Ink}};border-radius:22px;padding:0 6px 6px 0;">
    <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="background:#FFFFFF;border:2px solid {{.Ink}};border-radius:20px;overflow:hidden;">

      {{if .Festive}}<tr><td align="center" style="background:#E5484D;border-bottom:2px solid {{.Ink}};padding:9px 14px;font-family:{{.BodyFont}};font-size:13px;line-height:18px;font-weight:700;color:#FFFFFF;">&#127876; {{.Festive}} &#127873;</td></tr>{{end}}
      <!-- hero band -->
      <tr><td align="center" style="background:{{.Band}};padding:30px 24px 26px;border-bottom:2px solid {{.Ink}};">
        <div style="font-size:46px;line-height:52px;">{{.Emoji}}</div>
        <div style="margin-top:10px;font-family:{{.Font}};font-size:27px;line-height:32px;font-weight:800;color:{{.Ink}};">{{.Title}}</div>
      </td></tr>

      <tr><td style="padding:28px 20px 8px;font-family:{{.BodyFont}};font-size:16px;line-height:25px;color:{{.Ink}};">
        {{if .Intro}}<p style="margin:0 0 20px;">{{.Intro}}</p>{{end}}
        {{range .Paras}}<p style="margin:0 0 20px;white-space:pre-line;">{{.}}</p>{{end}}

        {{if .Code}}
        <table role="presentation" align="center" cellpadding="0" cellspacing="0" border="0" style="margin:6px auto 12px;"><tr>
          {{range .Code}}<td style="padding:0 2px;"><table role="presentation" cellpadding="0" cellspacing="0" border="0"><tr><td style="background:{{$.Ink}};border-radius:12px;padding:0 3px 3px 0;"><table role="presentation" cellpadding="0" cellspacing="0" border="0"><tr><td width="38" height="54" align="center" style="width:38px;height:54px;background:#FFF9F2;border:2px solid {{$.Ink}};border-radius:11px;font-family:'SFMono-Regular',Menlo,Consolas,'Courier New',monospace;font-size:27px;font-weight:800;color:{{$.Ink}};">{{.}}</td></tr></table></td></tr></table></td>{{end}}
        </tr></table>
        {{if .CodeNote}}<p style="margin:0 0 20px;text-align:center;font-size:14px;color:#6B6B80;">{{.CodeNote}}</p>{{end}}
        {{end}}

        {{if .Rows}}
        <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="margin:0 0 22px;background:#FFF9F2;border:2px solid {{.Ink}};border-radius:14px;">
          {{range $i, $r := .Rows}}<tr>
            <td style="padding:12px 16px;{{if $i}}border-top:1px solid rgba(26,26,46,0.12);{{end}}font-size:13px;font-weight:700;color:#6B6B80;text-transform:uppercase;letter-spacing:0.6px;" width="36%" valign="top">{{$r.Label}}</td>
            <td style="padding:12px 16px;{{if $i}}border-top:1px solid rgba(26,26,46,0.12);{{end}}font-size:15px;font-weight:700;color:{{$.Ink}};" valign="top">{{$r.Value}}</td>
          </tr>{{end}}
        </table>
        {{end}}

        {{if .Callout}}
        <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="margin:0 0 22px;"><tr>
          <td style="background:#FFF4CC;border:2px solid {{.Ink}};border-radius:14px;padding:14px 16px;font-size:14px;line-height:21px;color:{{.Ink}};">{{.Callout}}</td>
        </tr></table>
        {{end}}

        {{if .Button}}
        <table role="presentation" align="center" cellpadding="0" cellspacing="0" border="0" style="margin:8px auto 22px;"><tr>
          <td style="background:{{.Ink}};border-radius:999px;padding:0 4px 4px 0;">
            <table role="presentation" cellpadding="0" cellspacing="0" border="0"><tr>
              <td align="center" style="background:{{.Coral}};border:2px solid {{.Ink}};border-radius:999px;">
                <a href="{{.ButtonURL}}" style="display:inline-block;padding:14px 32px;font-family:{{.Font}};font-size:18px;font-weight:800;color:#FFFFFF;text-decoration:none;">{{.Button}}</a>
              </td>
            </tr></table>
          </td>
        </tr></table>
        {{end}}

        {{if .Outro}}<p style="margin:0 0 20px;font-size:14px;line-height:22px;color:#55556B;">{{.Outro}}</p>{{end}}
      </td></tr>
    </table>
  </td></tr>
  </table>

  <!-- get the app -->
  <table role="presentation" align="center" cellpadding="0" cellspacing="0" border="0" style="margin:22px auto 0;"><tr>
    <td align="center" colspan="2" style="padding:0 0 10px;font-family:{{.BodyFont}};font-size:13px;font-weight:700;color:{{.Ink}};">Get the Cribby app</td>
  </tr><tr>
    <td style="padding:0 5px;">
      <a href="{{.AppStore}}" style="display:block;background:{{.Ink}};border-radius:12px;padding:8px 18px;text-decoration:none;text-align:left;font-family:{{.BodyFont}};color:#FFFFFF;">
        <span style="display:block;font-size:10px;line-height:12px;color:#D8D8E4;">Download on the</span>
        <span style="display:block;font-size:17px;line-height:21px;font-weight:800;color:#FFFFFF;">App Store</span>
      </a>
    </td>
    <td style="padding:0 5px;">
      <a href="{{.PlayStore}}" style="display:block;background:{{.Ink}};border-radius:12px;padding:8px 18px;text-decoration:none;text-align:left;font-family:{{.BodyFont}};color:#FFFFFF;">
        <span style="display:block;font-size:10px;line-height:12px;color:#D8D8E4;">GET IT ON</span>
        <span style="display:block;font-size:17px;line-height:21px;font-weight:800;color:#FFFFFF;">&#9654; Google Play</span>
      </a>
    </td>
  </tr></table>

  <!-- footer -->
  <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="max-width:560px;">
  <tr><td align="center" style="padding:22px 12px 0;font-family:{{.BodyFont}};font-size:12px;line-height:19px;color:#8A8A9C;">
    {{if .Reason}}{{.Reason}}<br>{{end}}
    <a href="{{.Website}}" style="color:#8A8A9C;text-decoration:underline;">Cribby</a> &middot; student housing &amp; roommates<br>
    <a href="{{.Support}}" style="color:#8A8A9C;text-decoration:underline;">Help &amp; support</a> &middot; <a href="{{.Privacy}}" style="color:#8A8A9C;text-decoration:underline;">Privacy</a>{{if .Unsub}} &middot; <a href="{{.Unsub}}" style="color:#8A8A9C;text-decoration:underline;">Unsubscribe</a>{{end}}
  </td></tr>
  </table>

</td></tr>
</table>
</body>
</html>`))

// render builds the HTML and a matching plain-text version from the same view.
func render(v view) Message {
	var buf bytes.Buffer
	if err := layout.Execute(&buf, v); err != nil {
		// The template is static and the inputs are plain strings, so this can't happen
		// in practice; fall back to plain text rather than failing to send.
		return Message{Subject: v.Subject, HTML: "<p>" + template.HTMLEscapeString(plainText(v)) + "</p>", Text: plainText(v)}
	}
	return Message{Subject: v.Subject, HTML: buf.String(), Text: plainText(v)}
}

func plainText(v view) string {
	var b strings.Builder
	b.WriteString(v.Title + "\n\n")
	if v.Intro != "" {
		b.WriteString(v.Intro + "\n\n")
	}
	for _, p := range v.Paras {
		b.WriteString(p + "\n\n")
	}
	if len(v.Code) > 0 {
		b.WriteString("    " + strings.Join(v.Code, " ") + "\n")
		if v.CodeNote != "" {
			b.WriteString("    " + v.CodeNote + "\n")
		}
		b.WriteString("\n")
	}
	for _, r := range v.Rows {
		fmt.Fprintf(&b, "%s: %s\n", r.Label, r.Value)
	}
	if len(v.Rows) > 0 {
		b.WriteString("\n")
	}
	if v.Callout != "" {
		b.WriteString(v.Callout + "\n\n")
	}
	if v.Button != "" {
		fmt.Fprintf(&b, "%s: %s\n\n", v.Button, v.ButtonURL)
	}
	if v.Outro != "" {
		b.WriteString(v.Outro + "\n\n")
	}
	if v.Festive != "" {
		b.WriteString("** " + v.Festive + " **\n\n")
	}
	b.WriteString("--\nGet the Cribby app:\niPhone: " + v.AppStore + "\nAndroid: " + v.PlayStore + "\n\nCribby · student housing & roommates\n" + v.Website + "\nHelp: " + v.Support + "\n")
	if v.Reason != "" {
		b.WriteString(v.Reason + "\n")
	}
	if v.Unsub != "" {
		b.WriteString("Unsubscribe: " + v.Unsub + "\n")
	}
	return b.String()
}

// prettyDate turns "2026-12-01" into "Tue, Dec 1, 2026"; anything else is shown as given.
func prettyDate(s string) string {
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.Format("Mon, Jan 2, 2006")
	}
	return s
}

func digits(code string) []string {
	out := make([]string, 0, len(code))
	for _, r := range code {
		out = append(out, string(r))
	}
	return out
}

func minutesText(n int) string {
	if n == 1 {
		return "1 minute"
	}
	return fmt.Sprintf("%d minutes", n)
}

// VerificationEmail carries the 6-digit code that confirms a student's email address.
func VerificationEmail(code string, minutes int) Message {
	v := newView()
	v.Subject = "Your Cribby verification code"
	v.Preheader = "Use this code to verify your email — it expires in " + minutesText(minutes) + "."
	v.Emoji, v.Band = "✉️", brandSunshine
	v.Title = "Verify your email"
	v.Intro = "Welcome to Cribby! Enter this code in the app to confirm your email address and unlock roommate matching and messaging."
	v.Code = digits(code)
	v.CodeNote = "This code expires in " + minutesText(minutes) + "."
	v.Callout = "🔒 Cribby will never ask you for this code by phone, text or chat. Don't share it with anyone."
	v.Outro = "Didn't create a Cribby account? You can safely ignore this email — no account will be verified."
	v.Reason = "You're receiving this because someone used this email address to sign up for Cribby."
	return render(v)
}

// PasswordResetEmail carries the 6-digit code for the forgot-password flow.
func PasswordResetEmail(code string, minutes int) Message {
	v := newView()
	v.Subject = "Reset your Cribby password"
	v.Preheader = "Your password reset code — it expires in " + minutesText(minutes) + "."
	v.Emoji, v.Band = "🔑", brandViolet
	v.Title = "Reset your password"
	v.Intro = "We got a request to reset the password on your Cribby account. Enter this code in the app to choose a new one."
	v.Code = digits(code)
	v.CodeNote = "This code expires in " + minutesText(minutes) + "."
	v.Callout = "🔒 Cribby will never ask you for this code. If anyone does, it's a scam — don't share it."
	v.Outro = "Didn't ask to reset your password? Ignore this email — your password stays exactly as it is."
	v.Reason = "You're receiving this because a password reset was requested for your Cribby account."
	return render(v)
}

// BookingRequestEmail tells an admin (standing in for the landlord) that a student
// has asked to book a home.
func BookingRequestEmail(student, listing, moveIn string) Message {
	v := newView()
	v.Subject = "New booking request: " + listing
	v.Preheader = student + " wants to book " + listing + " — review the request."
	v.Emoji, v.Band = "📋", brandMint
	v.Title = "New booking request"
	v.Intro = "A student has asked to book a home on Cribby. Review it and approve or reject it from the admin dashboard."
	v.Rows = []kv{{"Student", student}, {"Home", listing}, {"Move-in", prettyDate(moveIn)}, {"Status", "Waiting for your decision"}}
	v.Button, v.ButtonURL = "Review request", adminURL
	v.Outro = "The student is notified by email as soon as you decide."
	v.Reason = "You're receiving this because you're a Cribby admin."
	return render(v)
}

// BookingDecisionEmail tells a student whether their booking request was approved.
func BookingDecisionEmail(listing, status string) Message {
	v := newView()
	v.Button, v.ButtonURL = "Open Cribby", websiteURL
	v.Reason = "You're receiving this because you requested a booking on Cribby."
	if status == "approved" {
		v.Subject = "Your booking request was approved 🎉"
		v.Preheader = "Good news — " + listing + " is yours to move into. Here's what happens next."
		v.Emoji, v.Band = "🎉", brandMint
		v.Title = "You're approved!"
		v.Intro = "Great news — your request for " + listing + " was approved."
		v.Rows = []kv{{"Home", listing}, {"Status", "Approved ✓"}}
		v.Callout = "Next steps: open the app to follow your move-in checklist — guarantor, lease, deposit and keys. Never pay a deposit outside the Cribby app."
		v.Outro = "Congratulations, and welcome to your new place!"
	} else {
		v.Subject = "An update on your booking request"
		v.Preheader = "Your request for " + listing + " wasn't approved this time — here are your next steps."
		v.Emoji, v.Band = "🏡", brandViolet
		v.Title = "Not this time"
		v.Intro = "Thanks for your interest in " + listing + ". Unfortunately your request wasn't approved this time."
		v.Rows = []kv{{"Home", listing}, {"Status", "Not approved"}}
		v.Callout = "Don't give up — there are plenty of other homes near your school. Open the app to keep searching, and try a roommate match too."
		v.Button = "Find another home"
	}
	return render(v)
}

// OwnerBookingRequestEmail tells a landlord that a student asked to book one of their listings.
func OwnerBookingRequestEmail(student, listing, moveIn string) Message {
	v := newView()
	v.Subject = "New booking request: " + listing
	v.Preheader = student + " wants to book " + listing + " — approve or decline."
	v.Emoji, v.Band = "📋", brandMint
	v.Title = "You have a booking request"
	v.Intro = "A student has asked to book your home on Cribby. Review the request and approve or decline it."
	v.Rows = []kv{{"Student", student}, {"Home", listing}, {"Move-in", prettyDate(moveIn)}, {"Status", "Waiting for your decision"}}
	v.Button, v.ButtonURL = "Review request", requestsURL
	v.Outro = "The student is notified by email as soon as you decide."
	v.Reason = "You're receiving this because you posted this home on Cribby."
	return render(v)
}

func clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return strings.TrimSpace(string(r[:n])) + "…"
}

// NewMessageEmail tells someone they have a new chat message. toLandlord is true when the
// recipient is the landlord (who answers from the website inbox); students reply in the app.
func NewMessageEmail(toLandlord bool, from, listing, preview string) Message {
	v := newView()
	v.Subject = "New message about " + listing
	v.Preheader = from + ": " + clip(preview, 90)
	v.Emoji, v.Band = "💬", brandSunshine
	v.Title = "New message"
	v.Rows = []kv{{"From", from}, {"About", listing}}
	v.Callout = "“" + clip(preview, 280) + "”"
	if toLandlord {
		v.Intro = from + " sent you a message about your listing. Quick replies get more bookings."
		v.Button, v.ButtonURL = "Open your inbox", inboxURL
		v.Reason = "You're receiving this because a student contacted you about a listing you posted on Cribby."
	} else {
		v.Intro = from + " replied to your message."
		v.Button, v.ButtonURL = "Open Cribby", websiteURL
		v.Outro = "Open the Cribby app and go to Chat to reply."
		v.Reason = "You're receiving this because you messaged a landlord on Cribby."
	}
	return render(v)
}

// RoommateMessageEmail tells a student that another student wrote to them.
func RoommateMessageEmail(from, preview string) Message {
	v := newView()
	v.Subject = from + " messaged you on Cribby"
	v.Preheader = from + ": " + clip(preview, 90)
	v.Emoji, v.Band = "👋", brandSunshine
	v.Title = "New roommate message"
	v.Intro = from + " wrote to you about sharing a home."
	v.Callout = "“" + clip(preview, 280) + "”"
	v.Button, v.ButtonURL = "Open Cribby", websiteURL
	v.Outro = "Open the Cribby app and go to Chat to reply. You can block or report anyone from the chat."
	v.Reason = "You're receiving this because you use roommate matching on Cribby."
	return render(v)
}

// LandlordVerificationEmail tells a landlord how their ID check went. On a rejection, note says why, so they know what to fix.
func LandlordVerificationEmail(approved bool, note string) Message {
	v := newView()
	v.Button, v.ButtonURL = "Open Cribby", websiteURL
	v.Reason = "You're receiving this because you sent your ID to get verified on Cribby."
	if approved {
		v.Subject = "You're a verified landlord on Cribby ✓"
		v.Preheader = "Your ID was checked. A ✓ Verified landlord badge now shows on your listings."
		v.Emoji, v.Band = "✅", brandMint
		v.Title = "You're verified!"
		v.Intro = "Thanks for sending your ID. We checked it, and your listings now carry the ✓ Verified landlord badge."
		v.Callout = "New homes you post go live straight away, and students see the badge, which helps them trust you and book faster."
		v.Button = "See my listings"
	} else {
		v.Subject = "We couldn't verify your ID yet"
		v.Preheader = "Here's what to fix, then send it again."
		v.Emoji, v.Band = "🪪", brandViolet
		v.Title = "Your ID wasn't approved yet"
		v.Intro = "We looked at the ID you sent, but couldn't approve it this time."
		if note != "" {
			v.Rows = []kv{{"Reason", note}}
		}
		v.Callout = "You can send it again: open Cribby, go to Profile and tap Get verified. A clear, well-lit photo of the whole ID works best."
		v.Button = "Try again"
	}
	return render(v)
}

// OrderEmail tells someone about a step in a marketplace order. The money is held by Cribby until the buyer has the item.
func OrderEmail(title, intro, item, callout string) Message {
	v := newView()
	v.Button, v.ButtonURL = "Open Cribby", websiteURL
	v.Reason = "You're receiving this because of an order on the Cribby marketplace."
	v.Subject, v.Preheader = title, intro
	v.Emoji, v.Band = "🛒", brandViolet
	v.Title, v.Intro = title, intro
	if item != "" {
		v.Rows = []kv{{"Item", item}}
	}
	v.Callout = callout
	return render(v)
}

// SearchAlertEmail: new homes match a search the student saved. At most five homes are named.
func SearchAlertEmail(searchName string, titles []string, total int) Message {
	v := newView()
	v.Button, v.ButtonURL = "See the homes", websiteURL
	v.Reason = "You're receiving this because you saved this search on Cribby. To stop, open the app: Profile, then Saved searches, and delete it."
	title := "A new home matches your search"
	if total > 1 {
		title = itoaEmail(total) + " new homes match your search"
	}
	v.Subject, v.Preheader = title, "“"+searchName+"”"
	v.Emoji, v.Band = "🔔", brandViolet
	v.Title, v.Intro = title, "Your saved search “"+searchName+"” has something new."
	for _, t := range titles {
		v.Rows = append(v.Rows, kv{"New", t})
	}
	if total > len(titles) {
		v.Callout = "…and " + itoaEmail(total-len(titles)) + " more. Open Cribby to see them all."
	}
	return render(v)
}

func itoaEmail(n int) string { return strconv.Itoa(n) }

// MarketingEmail is a message the Cribby team wrote to many people. body is plain text; a blank line starts a new
// paragraph. Every one carries an unsubscribe link, in the footer and as a mail header.
func MarketingEmail(subject, body, button, buttonURL, unsubURL string) Message {
	v := newView()
	v.Subject = subject
	v.Emoji, v.Band = "🏠", brandSunshine
	v.Title = subject
	var paras []string
	for _, p := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n\n") {
		if p = strings.TrimSpace(p); p != "" {
			paras = append(paras, p)
		}
	}
	if len(paras) > 0 {
		v.Preheader = clip(paras[0], 100)
		v.Intro, paras = paras[0], paras[1:]
	}
	v.Paras = paras
	if button != "" && buttonURL != "" {
		v.Button, v.ButtonURL = button, buttonURL
	} else {
		v.Button, v.ButtonURL = "Open Cribby", websiteURL
	}
	v.Reason = "You're receiving this because you have a Cribby account."
	v.Unsub = unsubURL
	m := render(v)
	m.Headers = map[string]string{
		"List-Unsubscribe":      "<" + unsubURL + ">",
		"List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
	}
	return m
}
