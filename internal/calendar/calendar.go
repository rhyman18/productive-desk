package calendar

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type Source interface {
	Events(ctx context.Context, calendarID string, from, to time.Time) ([]Event, error)
}

type Writer interface {
	CanWrite(ctx context.Context) bool
	CreateEvent(ctx context.Context, calendarID string, w EventWrite) (Event, error)
	UpdateEvent(ctx context.Context, calendarID, eventID string, w EventWrite) (Event, error)
	DeleteEvent(ctx context.Context, calendarID, eventID string) error
}

var ErrInvalidInput = errors.New("invalid event")

type EventInput struct {
	Title   string `json:"title"`
	Date    string `json:"date"`
	Time    string `json:"time"`
	Minutes int    `json:"minutes"`
	AllDay  bool   `json:"allDay"`
	Meet    bool   `json:"meet"`
}

func (in EventInput) toWrite() (EventWrite, error) {
	title := strings.Join(strings.Fields(in.Title), " ")
	if title == "" || utf8.RuneCountInString(title) > 200 {
		return EventWrite{}, fmt.Errorf("%w: title must be 1-200 characters", ErrInvalidInput)
	}
	day, err := time.ParseInLocation("2006-01-02", in.Date, time.Local)
	if err != nil || day.Year() < 2000 || day.Year() > 2100 {
		return EventWrite{}, fmt.Errorf("%w: date must look like 2026-12-10", ErrInvalidInput)
	}
	if in.AllDay {
		return EventWrite{Title: title, Start: day, End: day.AddDate(0, 0, 1), AllDay: true, Meet: in.Meet}, nil
	}
	clock, err := time.Parse("15:04", in.Time)
	if err != nil {
		return EventWrite{}, fmt.Errorf("%w: time must look like 14:30", ErrInvalidInput)
	}
	if in.Minutes < 5 || in.Minutes > 24*60 {
		return EventWrite{}, fmt.Errorf("%w: duration must be 5-1440 minutes", ErrInvalidInput)
	}
	start := time.Date(day.Year(), day.Month(), day.Day(), clock.Hour(), clock.Minute(), 0, 0, time.Local)
	return EventWrite{Title: title, Start: start, End: start.Add(time.Duration(in.Minutes) * time.Minute), Meet: in.Meet}, nil
}

type Holiday struct {
	Date   string `json:"date"`
	Name   string `json:"name"`
	DayOff bool   `json:"dayOff"`
}

type MonthView struct {
	Status    string     `json:"status"`
	Month     string     `json:"month"`
	EventDays []string   `json:"eventDays"`
	Events    []Event    `json:"events"`
	Holidays  []Holiday  `json:"holidays"`
	Upcoming  []Event    `json:"upcoming"`
	CanWrite  bool       `json:"canWrite"`
	SyncedAt  *time.Time `json:"syncedAt,omitempty"`
}

const holidayTTL = 6 * time.Hour

const (
	StatusOK            = "ok"
	StatusNotConfigured = "not_configured"
	StatusNotConnected  = "not_connected"
	StatusSyncFailed    = "sync_failed"
)

type entry struct {
	events []Event
	at     time.Time
}

type Service struct {
	src        Source
	writer     Writer
	calendarID string
	holidayID  string
	ttl        time.Duration
	now        func() time.Time
	log        *slog.Logger

	mu    sync.Mutex
	cache map[string]entry
}

func NewService(src Source, writer Writer, calendarID, holidayID string, ttl time.Duration, now func() time.Time, log *slog.Logger) *Service {
	return &Service{src: src, writer: writer, calendarID: calendarID, holidayID: holidayID, ttl: ttl, now: now, log: log, cache: map[string]entry{}}
}

func (s *Service) Create(ctx context.Context, in EventInput) (Event, error) {
	w, err := in.toWrite()
	if err != nil {
		return Event{}, err
	}
	ev, err := s.writer.CreateEvent(ctx, s.calendarID, w)
	if err != nil {
		return Event{}, err
	}
	s.invalidate()
	s.log.Info("calendar event created", "event_id", ev.ID, "all_day", w.AllDay, "meet", w.Meet)
	return ev, nil
}

func (s *Service) Update(ctx context.Context, eventID string, in EventInput) (Event, error) {
	w, err := in.toWrite()
	if err != nil {
		return Event{}, err
	}
	ev, err := s.writer.UpdateEvent(ctx, s.calendarID, eventID, w)
	if err != nil {
		return Event{}, err
	}
	s.invalidate()
	s.log.Info("calendar event updated", "event_id", eventID)
	return ev, nil
}

func (s *Service) Delete(ctx context.Context, eventID string) error {
	if err := s.writer.DeleteEvent(ctx, s.calendarID, eventID); err != nil {
		return err
	}
	s.invalidate()
	s.log.Info("calendar event deleted", "event_id", eventID)
	return nil
}

func (s *Service) invalidate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.cache {
		if !strings.HasPrefix(k, "h:") {
			delete(s.cache, k)
		}
	}
}

func (s *Service) Month(ctx context.Context, year int, month time.Month) MonthView {
	now := s.now()
	first := time.Date(year, month, 1, 0, 0, 0, 0, time.Local)
	gridStart := first.AddDate(0, 0, -int((first.Weekday()+6)%7))
	gridEnd := gridStart.AddDate(0, 0, 42)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)

	v := MonthView{Status: StatusOK, Month: first.Format("2006-01"), EventDays: []string{}, Events: []Event{}, Holidays: []Holiday{}, Upcoming: []Event{}}

	monthEvents, monthAt, err := s.fetch(ctx, "m:"+v.Month, s.calendarID, gridStart, gridEnd, s.ttl)
	if err != nil {
		v.Status = statusFor(err)
	}
	upEvents, upAt, err := s.fetch(ctx, "u:"+today.Format("2006-01-02"), s.calendarID, today, today.AddDate(0, 0, 2), s.ttl)
	if err != nil && v.Status == StatusOK {
		v.Status = statusFor(err)
	}
	if s.holidayID != "" && v.Status != StatusNotConfigured && v.Status != StatusNotConnected {
		if hol, _, _ := s.fetch(ctx, "h:"+v.Month, s.holidayID, gridStart, gridEnd, holidayTTL); hol != nil {
			v.Holidays = holidays(hol, gridStart, gridEnd)
		}
	}

	v.CanWrite = s.writer != nil && s.writer.CanWrite(ctx)
	v.EventDays = eventDays(monthEvents, gridStart, gridEnd)
	if monthEvents != nil {
		v.Events = monthEvents
	}
	if upEvents != nil {
		v.Upcoming = upEvents
	}
	if synced := oldest(monthAt, upAt); !synced.IsZero() {
		v.SyncedAt = &synced
	}
	return v
}

func (s *Service) fetch(ctx context.Context, key, calendarID string, from, to time.Time, ttl time.Duration) ([]Event, time.Time, error) {
	s.mu.Lock()
	cached, ok := s.cache[key]
	s.mu.Unlock()
	now := s.now()
	if ok && now.Sub(cached.at) < ttl {
		return cached.events, cached.at, nil
	}

	events, err := s.src.Events(ctx, calendarID, from, to)
	if err != nil {
		if !errors.Is(err, ErrNotConfigured) && !errors.Is(err, ErrNotConnected) {
			s.log.Warn("calendar sync failed", "range", key, "err", err)
		}
		if ok {
			return cached.events, cached.at, err
		}
		return nil, time.Time{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for k, e := range s.cache {
		if now.Sub(e.at) > holidayTTL {
			delete(s.cache, k)
		}
	}
	s.cache[key] = entry{events: events, at: now}
	return events, now, nil
}

func statusFor(err error) string {
	switch {
	case errors.Is(err, ErrNotConfigured):
		return StatusNotConfigured
	case errors.Is(err, ErrNotConnected):
		return StatusNotConnected
	default:
		return StatusSyncFailed
	}
}

func eventDays(events []Event, from, to time.Time) []string {
	seen := map[string]bool{}
	days := []string{}
	for _, e := range events {
		for _, key := range spanDays(e, from, to) {
			if !seen[key] {
				seen[key] = true
				days = append(days, key)
			}
		}
	}
	return days
}

func holidays(events []Event, from, to time.Time) []Holiday {
	res := []Holiday{}
	for _, e := range events {
		dayOff := isDayOff(e.Description)
		for _, key := range spanDays(e, from, to) {
			res = append(res, Holiday{Date: key, Name: e.Title, DayOff: dayOff})
		}
	}
	return res
}

// NOTE: Google's holiday calendars mark days off as "Hari libur nasional" (id) or "Public holiday" (en)
// on the first description line; observances ("Perayaan" / "Observance") are not days off.
func isDayOff(description string) bool {
	first, _, _ := strings.Cut(strings.ToLower(description), "\n")
	return strings.Contains(first, "hari libur") || strings.Contains(first, "public holiday")
}

func spanDays(e Event, from, to time.Time) []string {
	var days []string
	start := time.Date(e.Start.Year(), e.Start.Month(), e.Start.Day(), 0, 0, 0, 0, time.Local)
	last := e.End.Add(-time.Nanosecond)
	for d := start; !d.After(last) && d.Before(to); d = d.AddDate(0, 0, 1) {
		if !d.Before(from) {
			days = append(days, d.Format("2006-01-02"))
		}
	}
	return days
}

func oldest(a, b time.Time) time.Time {
	switch {
	case a.IsZero():
		return b
	case b.IsZero():
		return a
	case a.Before(b):
		return a
	default:
		return b
	}
}
