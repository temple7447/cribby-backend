package store

import (
	"context"
	"fmt"
	"sort"

	"campus-backend/internal/db"
	"campus-backend/internal/model"
)

// counterpart_user_id is only meaningful for roommate-kind conversations: the
// other participant's user id, when there is a real User on the other end
// (landlords aren't User-backed accounts yet).
const conversationCols = `c.id, c.user_id, c.kind, c.listing_id, c.roommate_profile_id,
	CASE WHEN c.kind = 'roommate' THEN rp.user_id END, c.title, c.subtitle, c.emoji, c.grad, c.created_at`

const conversationFrom = ` FROM conversations c LEFT JOIN roommate_profiles rp ON rp.id = c.roommate_profile_id `

func scanConversation(s rowScanner) (model.Conversation, error) {
	var c model.Conversation
	err := s.Scan(&c.ID, &c.UserID, &c.Kind, &c.ListingID, &c.RoommateProfileID, &c.CounterpartUserID,
		&c.Title, &c.Subtitle, &c.Emoji, &c.Grad, &c.CreatedAt)
	c.Messages = []model.Message{}
	return c, err
}

func scanMessage(s rowScanner) (model.Message, error) {
	var m model.Message
	err := s.Scan(&m.ID, &m.ConversationID, &m.Sender, &m.Text, &m.CreatedAt)
	return m, err
}

func loadMessages(ctx context.Context, ex db.Executor, convos []model.Conversation) error {
	for i := range convos {
		msgs, err := queryList(ctx, ex, scanMessage,
			`SELECT id, conversation_id, sender, text, created_at FROM messages
			 WHERE conversation_id = ? ORDER BY created_at ASC, id ASC`, convos[i].ID)
		if err != nil {
			return err
		}
		if convos[i].Incoming { // "me" in the table is whoever started the chat
			for j := range msgs {
				switch msgs[j].Sender {
				case "me":
					msgs[j].Sender = "them"
				case "them":
					msgs[j].Sender = "me"
				}
			}
		}
		convos[i].Messages = msgs
	}
	return nil
}

// Roommate chats someone else started with this person's roommate post. They are read from the other side:
// the title is whoever wrote first. Chats with nothing said in them are left out.
const incomingSQL = `SELECT c.id, c.user_id, c.kind, c.listing_id, their.id, c.user_id, u.display_name, u.name,
	COALESCE(their.school, u.school), COALESCE(their.emoji, '🎓'), COALESCE(their.grad, c.grad), c.created_at
	FROM conversations c JOIN roommate_profiles mine ON mine.id = c.roommate_profile_id JOIN users u ON u.id = c.user_id
	LEFT JOIN roommate_profiles their ON their.user_id = c.user_id
	WHERE c.kind = 'roommate' AND mine.user_id = ? AND c.user_id <> mine.user_id
	AND EXISTS (SELECT 1 FROM messages m WHERE m.conversation_id = c.id) `

func scanIncoming(s rowScanner) (model.Conversation, error) {
	c := model.Conversation{Incoming: true, Messages: []model.Message{}}
	var display, name string
	err := s.Scan(&c.ID, &c.UserID, &c.Kind, &c.ListingID, &c.RoommateProfileID, &c.CounterpartUserID,
		&display, &name, &c.Subtitle, &c.Emoji, &c.Grad, &c.CreatedAt)
	c.Title = firstName(display, name)
	return c, err
}

// RoommateChatBetween finds the chat between two people, whoever started it. 0 if they have never spoken.
func RoommateChatBetween(ctx context.Context, ex db.Executor, a, b int) (int, error) {
	ids, err := queryList(ctx, ex, func(s rowScanner) (int, error) {
		var id int
		return id, s.Scan(&id)
	}, `SELECT c.id FROM conversations c JOIN roommate_profiles rp ON rp.id = c.roommate_profile_id
		WHERE c.kind = 'roommate' AND ((c.user_id = ? AND rp.user_id = ?) OR (c.user_id = ? AND rp.user_id = ?))
		AND EXISTS (SELECT 1 FROM messages m WHERE m.conversation_id = c.id) ORDER BY c.id LIMIT 1`, a, b, b, a)
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	return ids[0], nil
}

func ListConversationsForUser(ctx context.Context, ex db.Executor, userID int) ([]model.Conversation, error) {
	convos, err := queryList(ctx, ex, scanConversation,
		`SELECT `+conversationCols+conversationFrom+`WHERE c.user_id = ? ORDER BY c.created_at DESC, c.id DESC`, userID)
	if err != nil {
		return nil, err
	}
	incoming, err := queryList(ctx, ex, scanIncoming, incomingSQL+`ORDER BY c.created_at DESC, c.id DESC`, userID)
	if err != nil {
		return nil, err
	}
	if len(incoming) > 0 {
		convos = append(convos, incoming...)
		sort.SliceStable(convos, func(i, j int) bool { return convos[i].CreatedAt.After(convos[j].CreatedAt.Time) })
	}
	return convos, loadMessages(ctx, ex, convos)
}

func ConversationForUser(ctx context.Context, ex db.Executor, id, userID int) (*model.Conversation, error) {
	c, err := queryOne(ctx, ex, scanConversation,
		`SELECT `+conversationCols+conversationFrom+`WHERE c.id = ? AND c.user_id = ?`, id, userID)
	if err == nil && c == nil {
		c, err = queryOne(ctx, ex, scanIncoming, incomingSQL+`AND c.id = ?`, userID, id)
	}
	if err != nil || c == nil {
		return c, err
	}
	one := []model.Conversation{*c}
	if err := loadMessages(ctx, ex, one); err != nil {
		return nil, err
	}
	return &one[0], nil
}

func AddMessage(ctx context.Context, ex db.Executor, conversationID int, sender, text string) (*model.Message, error) {
	return AddMessageRead(ctx, ex, conversationID, sender, text, true)
}

// AddMessageRead is AddMessage with an explicit read flag: a student's message to a landlord is
// stored unread until the landlord opens the conversation.
func AddMessageRead(ctx context.Context, ex db.Executor, conversationID int, sender, text string, read bool) (*model.Message, error) {
	id, err := ex.InsertID(ctx, `INSERT INTO messages (conversation_id, sender, text, read) VALUES (?,?,?,?)`,
		conversationID, sender, text, read)
	if err != nil {
		return nil, err
	}
	return queryOne(ctx, ex, scanMessage,
		`SELECT id, conversation_id, sender, text, created_at FROM messages WHERE id = ?`, id)
}

// FindOrCreateConversation returns the user's existing conversation for this
// (kind, listing, roommate profile) tuple, or creates one titled from the
// thing being discussed.
func FindOrCreateConversation(ctx context.Context, ex db.Executor, userID int, kind string, listingID, roommateProfileID *int) (*model.Conversation, error) {
	// A NULL id must be matched with IS NULL, not "= NULL".
	cond := func(col string, v *int) (string, []any) {
		if v == nil {
			return col + " IS NULL", nil
		}
		return col + " = ?", []any{*v}
	}
	lc, la := cond("c.listing_id", listingID)
	rc, ra := cond("c.roommate_profile_id", roommateProfileID)
	args := append(append([]any{userID, kind}, la...), ra...)
	existing, err := queryOne(ctx, ex, scanConversation,
		`SELECT `+conversationCols+conversationFrom+
			fmt.Sprintf(`WHERE c.user_id = ? AND c.kind = ? AND %s AND %s ORDER BY c.id LIMIT 1`, lc, rc), args...)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		one := []model.Conversation{*existing}
		if err := loadMessages(ctx, ex, one); err != nil {
			return nil, err
		}
		return &one[0], nil
	}

	title, subtitle, emoji, grad := "New chat", "", "💬", "from-violet to-mint"
	switch {
	case kind == "landlord" && listingID != nil:
		if l, err := ListingByID(ctx, ex, *listingID); err != nil {
			return nil, err
		} else if l != nil {
			title, subtitle, emoji, grad = l.LandlordName, l.Title, "👩‍💼", l.Grad
		}
	case kind == "roommate" && roommateProfileID != nil:
		if r, err := RoommateByID(ctx, ex, *roommateProfileID); err != nil {
			return nil, err
		} else if r != nil {
			title, subtitle, emoji, grad = r.Name, r.School+" · "+r.Year, r.Emoji, r.Grad
		}
	}

	id, err := ex.InsertID(ctx, `INSERT INTO conversations (user_id, kind, listing_id, roommate_profile_id, title, subtitle, emoji, grad)
		VALUES (?,?,?,?,?,?,?,?)`, userID, kind, listingID, roommateProfileID, title, subtitle, emoji, grad)
	if err != nil {
		return nil, err
	}
	return ConversationForUser(ctx, ex, id, userID)
}
