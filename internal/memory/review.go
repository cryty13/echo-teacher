package memory

import (
	"context"
	"errors"
	"sort"
	"time"
)

// Kinds of review item.
const (
	ReviewMistake = "mistake" // Front: what the student said; Back: the right form
	ReviewWord    = "word"    // Front: the Portuguese meaning; Back: the English word
)

// ReviewItem is one thing to practise again, scheduled with growing gaps
// (spaced repetition): each time it is remembered the next review moves
// further away; when it is forgotten it comes back the next day.
type ReviewItem struct {
	ID        int64     `json:"id"`
	Kind      string    `json:"kind"`
	Front     string    `json:"front"`
	Back      string    `json:"back"`
	Detail    string    `json:"detail,omitempty"`   // explanation
	Sentence  string    `json:"sentence,omitempty"` // the whole corrected sentence
	CreatedAt time.Time `json:"createdAt"`
	DueAt     time.Time `json:"dueAt"`
	Stage     int       `json:"stage"` // index into reviewGaps
	Reviews   int       `json:"reviews"`
	Lapses    int       `json:"lapses"`
}

// reviewGaps is how long to wait after each successful review.
var reviewGaps = []time.Duration{
	1 * 24 * time.Hour,
	3 * 24 * time.Hour,
	7 * 24 * time.Hour,
	14 * 24 * time.Hour,
	30 * 24 * time.Hour,
	60 * 24 * time.Hour,
}

const maxDuePerSession = 20

// ErrNoReview is returned when a review item does not exist.
var ErrNoReview = errors.New("item de revisão não encontrado")

func reviewKey(kind, front, back string) string {
	return kind + "|" + normalize(front) + "|" + normalize(back)
}

// scheduleReviews turns a lesson's mistakes and words into review items. A
// mistake or word that is already scheduled starts over: it was missed again.
func (m *Memory) scheduleReviews(ctx context.Context, mistakes []Mistake, words []Word) error {
	if len(mistakes) == 0 && len(words) == 0 {
		return nil
	}
	existing, err := m.store.Reviews(ctx)
	if err != nil {
		return err
	}
	byKey := map[string]ReviewItem{}
	for _, it := range existing {
		byKey[reviewKey(it.Kind, it.Front, it.Back)] = it
	}
	now := m.now()
	first := now.Add(reviewGaps[0])
	var fresh []ReviewItem
	add := func(it ReviewItem) error {
		k := reviewKey(it.Kind, it.Front, it.Back)
		if old, ok := byKey[k]; ok {
			if old.Stage == 0 && !old.DueAt.After(first) {
				return nil // already at the start
			}
			old.Stage, old.DueAt = 0, first
			old.Lapses++
			if it.Sentence != "" {
				old.Sentence, old.Detail = it.Sentence, it.Detail
			}
			byKey[k] = old
			return m.store.UpdateReview(ctx, old)
		}
		it.CreatedAt, it.DueAt = now, first
		byKey[k] = it
		fresh = append(fresh, it)
		return nil
	}
	for _, e := range mistakes {
		if normalize(e.Wrong) == "" || normalize(e.Right) == "" || normalize(e.Wrong) == normalize(e.Right) {
			continue
		}
		if err := add(ReviewItem{Kind: ReviewMistake, Front: e.Wrong, Back: e.Right, Detail: e.Explanation, Sentence: e.Sentence}); err != nil {
			return err
		}
	}
	for _, w := range words {
		if err := add(ReviewItem{Kind: ReviewWord, Front: w.Translation, Back: w.Text}); err != nil {
			return err
		}
	}
	if len(fresh) == 0 {
		return nil
	}
	return m.store.AddReviews(ctx, fresh)
}

// Due returns what should be reviewed now (oldest first, at most 20) and how
// many items are scheduled in total. With early, items that are not due yet
// are included too, for a student who wants to practise ahead of time.
func (m *Memory) Due(ctx context.Context, early bool) (due []ReviewItem, total int, err error) {
	all, err := m.store.Reviews(ctx)
	if err != nil {
		return nil, 0, err
	}
	now := m.now()
	due = []ReviewItem{}
	for _, it := range all {
		if early || !it.DueAt.After(now) {
			due = append(due, it)
		}
	}
	sort.SliceStable(due, func(i, j int) bool { return due[i].DueAt.Before(due[j].DueAt) })
	if len(due) > maxDuePerSession {
		due = due[:maxDuePerSession]
	}
	return due, len(all), nil
}

// Grade records the result of reviewing one item and schedules the next time.
func (m *Memory) Grade(ctx context.Context, id int64, remembered bool) (ReviewItem, error) {
	all, err := m.store.Reviews(ctx)
	if err != nil {
		return ReviewItem{}, err
	}
	for _, it := range all {
		if it.ID != id {
			continue
		}
		now := m.now()
		it.Reviews++
		if remembered {
			gap := reviewGaps[min(it.Stage+1, len(reviewGaps)-1)]
			if it.Stage < len(reviewGaps)-1 {
				it.Stage++
			}
			it.DueAt = now.Add(gap)
		} else {
			it.Stage = 0
			it.Lapses++
			it.DueAt = now.Add(reviewGaps[0])
		}
		return it, m.store.UpdateReview(ctx, it)
	}
	return ReviewItem{}, ErrNoReview
}
