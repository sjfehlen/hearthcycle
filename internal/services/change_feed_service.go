package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/sjfehlen/hearthcycle/internal/models"
	"github.com/sjfehlen/hearthcycle/internal/security"
)

// Change feed: lets an API client (the Home Assistant integration) find out what
// changed since it last looked, and optionally be told that something changed.
//
// GET /api/v1/changes?since=<cursor> answers with the days whose row changed
// after the cursor, the dates deleted after it (day_tombstones), whether the
// owner wiped all data after it, and the cursor to send next time. The next
// cursor deliberately overlaps the read by changeFeedCursorOverlap: a write that
// stamped its row just before the read but committed just after it is reported
// again next time rather than lost. Clients apply the feed idempotently by date.
//
// The optional push (change webhook) carries no health data: it says only that
// something changed, and the client then reads the feed with its key.

const (
	// changeFeedCursorOverlap is how far the next cursor is moved back from the
	// moment of the read. See the package comment above.
	changeFeedCursorOverlap = 5 * time.Second
	// changeNotifyDebounce coalesces a burst of writes into one notice.
	changeNotifyDebounce = 2 * time.Second
	// ChangeWebhookEventType is the Type of a change notice.
	ChangeWebhookEventType = "days_changed"
)

var (
	// ErrChangeFeedCursorInvalid is returned for a since value that is not an
	// RFC 3339 time.
	ErrChangeFeedCursorInvalid = errors.New("change feed cursor invalid")
	// ErrChangeFeedLoad wraps a repository read failure.
	ErrChangeFeedLoad = errors.New("change feed load failed")
	// ErrChangeWebhookPersist wraps a change webhook write failure.
	ErrChangeWebhookPersist = errors.New("change webhook persist failed")
)

// ChangeFeedRepository is the narrow read seam of the feed.
type ChangeFeedRepository interface {
	ListUpdatedSince(ctx context.Context, userID uint, since time.Time) ([]models.DailyLog, error)
	ListDayTombstonesSince(ctx context.Context, userID uint, since time.Time) ([]models.DayTombstone, error)
	StampChangedBy(ctx context.Context, userID uint, dayStart time.Time, dayEnd time.Time, label string) error
}

// MaxChangeSourceLength bounds the X-Source label stored on a day.
const MaxChangeSourceLength = 60

// NormalizeChangeSource cleans a client's X-Source label: control characters
// dropped, spaces trimmed, cut to MaxChangeSourceLength runes.
func NormalizeChangeSource(raw string) string {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, raw)
	cleaned = strings.TrimSpace(cleaned)
	if runes := []rune(cleaned); len(runes) > MaxChangeSourceLength {
		cleaned = strings.TrimSpace(string(runes[:MaxChangeSourceLength]))
	}
	return cleaned
}

// RecordDaySource stamps who changed the owner's day (the calendar day
// starting at day in location). An empty label marks a web-app change.
func (service *ChangeFeedService) RecordDaySource(ctx context.Context, userID uint, day time.Time, location *time.Location, label string) error {
	dayStart, dayEnd := DayRange(day, location)
	return service.logs.StampChangedBy(ctx, userID, dayStart, dayEnd, NormalizeChangeSource(label))
}

// ChangeFeed is one answer of the feed.
type ChangeFeed struct {
	// Days are the rows that changed after the cursor, oldest change first.
	Days []models.DailyLog
	// Deleted are the dates deleted after the cursor and not written again.
	Deleted []time.Time
	// Reset is true when the owner wiped all data after the cursor (or no
	// cursor was given): the client must drop what it holds and use Days alone.
	Reset bool
	// Cursor is the since value for the next call.
	Cursor time.Time
}

// ChangeFeedService builds the feed.
type ChangeFeedService struct {
	logs ChangeFeedRepository
}

// NewChangeFeedService wires the feed from the day log repository.
func NewChangeFeedService(logs ChangeFeedRepository) *ChangeFeedService {
	return &ChangeFeedService{logs: logs}
}

// ParseChangeFeedCursor reads a since value. An empty value means "from the
// beginning" and is reported as the zero time.
func ParseChangeFeedCursor(raw string) (time.Time, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return time.Time{}, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, ErrChangeFeedCursorInvalid
	}
	return parsed.UTC(), nil
}

// ChangesSince returns what changed for the owner after since. now is the moment
// of the read.
func (service *ChangeFeedService) ChangesSince(ctx context.Context, user *models.User, since time.Time, now time.Time) (ChangeFeed, error) {
	if user == nil || user.ID == 0 {
		return ChangeFeed{}, fmt.Errorf("%w: owner required", ErrChangeFeedLoad)
	}
	feed := ChangeFeed{Cursor: now.UTC().Add(-changeFeedCursorOverlap)}
	if since.IsZero() || (user.DataResetAt != nil && user.DataResetAt.After(since)) {
		feed.Reset = true
		since = time.Time{}
	}
	days, err := service.logs.ListUpdatedSince(ctx, user.ID, since)
	if err != nil {
		return ChangeFeed{}, fmt.Errorf("%w: %v", ErrChangeFeedLoad, err)
	}
	feed.Days = days
	if feed.Reset {
		return feed, nil
	}
	tombstones, err := service.logs.ListDayTombstonesSince(ctx, user.ID, since)
	if err != nil {
		return ChangeFeed{}, fmt.Errorf("%w: %v", ErrChangeFeedLoad, err)
	}
	present := make(map[string]struct{}, len(days))
	for _, day := range days {
		present[day.Date.UTC().Format("2006-01-02")] = struct{}{}
	}
	for _, tombstone := range tombstones {
		if _, rewritten := present[tombstone.Date.UTC().Format("2006-01-02")]; rewritten {
			continue
		}
		feed.Deleted = append(feed.Deleted, tombstone.Date.UTC())
	}
	return feed, nil
}

// aadForChangeWebhookURL binds an encrypted change webhook URL to one owner's
// row, like aadForWebhookURL.
func aadForChangeWebhookURL(userID uint) []byte {
	return []byte(fmt.Sprintf("hearthcycle.field.change_webhook_url:%d", userID))
}

// ChangeWebhookRepository is the persistence seam of the change webhook.
type ChangeWebhookRepository interface {
	LoadSettingsByID(ctx context.Context, userID uint) (models.User, error)
	UpdateByID(ctx context.Context, userID uint, updates map[string]any) error
}

// ChangeWebhookService stores the change webhook URL and delivers change
// notices to it.
type ChangeWebhookService struct {
	base      context.Context
	users     ChangeWebhookRepository
	deliverer WebhookDeliverer
	secretKey []byte

	mu      sync.Mutex
	pending map[uint]*time.Timer
	// debounce is changeNotifyDebounce, overridable in tests.
	debounce time.Duration
}

// NewChangeWebhookService wires the service. deliverer may be nil, which turns
// delivery off (stored URLs are kept).
//
// base is the process-lifetime context the debounced deliveries run under: a
// notice fires after the request that caused it has finished, so it cannot use
// that request's context.
func NewChangeWebhookService(base context.Context, users ChangeWebhookRepository, deliverer WebhookDeliverer, secretKey []byte) *ChangeWebhookService {
	return &ChangeWebhookService{
		base:      base,
		users:     users,
		deliverer: deliverer,
		secretKey: secretKey,
		pending:   map[uint]*time.Timer{},
		debounce:  changeNotifyDebounce,
	}
}

// ChangeWebhookStatus is the render-safe view of the owner's change webhook.
type ChangeWebhookStatus struct {
	Configured bool
	Host       string
}

// SaveURL validates, encrypts and stores the owner's change webhook URL. An
// empty URL removes it.
func (service *ChangeWebhookService) SaveURL(ctx context.Context, userID uint, raw string) error {
	if userID == 0 {
		return fmt.Errorf("%w: owner required", ErrChangeWebhookPersist)
	}
	value := strings.TrimSpace(raw)
	stored := ""
	if value != "" {
		validated, err := ValidateWebhookURL(value)
		if err != nil {
			return err
		}
		ciphertext, err := security.EncryptField(validated, service.secretKey, aadForChangeWebhookURL(userID))
		if err != nil {
			return fmt.Errorf("%w: %v", ErrChangeWebhookPersist, err)
		}
		stored = ciphertext
	}
	if err := service.users.UpdateByID(ctx, userID, map[string]any{"change_webhook_url": stored}); err != nil {
		return fmt.Errorf("%w: %v", ErrChangeWebhookPersist, err)
	}
	return nil
}

// Status describes the owner's change webhook without revealing its URL beyond
// the host.
func (service *ChangeWebhookService) Status(user *models.User) ChangeWebhookStatus {
	if user == nil || strings.TrimSpace(user.ChangeWebhookURL) == "" {
		return ChangeWebhookStatus{}
	}
	plaintext, err := service.decrypt(user.ID, user.ChangeWebhookURL)
	if err != nil {
		return ChangeWebhookStatus{Configured: true}
	}
	return ChangeWebhookStatus{Configured: true, Host: hostOnly(plaintext)}
}

func (service *ChangeWebhookService) decrypt(userID uint, ciphertext string) (string, error) {
	plaintext, _, err := security.DecryptField(ciphertext, service.secretKey, aadForChangeWebhookURL(userID))
	return plaintext, err
}

// Notify schedules a change notice for the owner. Calls within the debounce
// window coalesce into one notice. It never blocks the caller.
func (service *ChangeWebhookService) Notify(userID uint) {
	if service == nil || service.deliverer == nil || userID == 0 {
		return
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	if timer, waiting := service.pending[userID]; waiting {
		timer.Reset(service.debounce)
		return
	}
	service.pending[userID] = time.AfterFunc(service.debounce, func() {
		service.mu.Lock()
		delete(service.pending, userID)
		service.mu.Unlock()
		service.deliver(service.base, userID)
	})
}

func (service *ChangeWebhookService) deliver(ctx context.Context, userID uint) {
	user, err := service.users.LoadSettingsByID(ctx, userID)
	if err != nil || strings.TrimSpace(user.ChangeWebhookURL) == "" {
		return
	}
	plaintext, err := service.decrypt(userID, user.ChangeWebhookURL)
	if err != nil {
		log.Printf("change webhook skipped: reason=decrypt_failed")
		return
	}
	payload := WebhookPayload{
		Title:      "HearthCycle",
		Message:    "Your HearthCycle data changed.",
		Disclaimer: "Estimates only. Not medical advice or a method of contraception.",
		Type:       ChangeWebhookEventType,
		EventDate:  time.Now().UTC().Format("2006-01-02"),
	}
	_ = service.deliverer.Deliver(ctx, plaintext, payload)
}
