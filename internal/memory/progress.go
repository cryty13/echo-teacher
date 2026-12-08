package memory

import (
	"context"
	"time"
)

// Week is one calendar week (Monday to Sunday) of study.
type Week struct {
	Start    time.Time `json:"start"` // Monday, 00:00 local time
	Lessons  int       `json:"lessons"`
	Minutes  int       `json:"minutes"`
	Turns    int       `json:"turns"`
	Mistakes int       `json:"mistakes"`
}

// Progress is how the student has been doing over time.
type Progress struct {
	Lessons  int `json:"lessons"`
	Minutes  int `json:"minutes"`
	Turns    int `json:"turns"`
	Mistakes int `json:"mistakes"`
	// Streak is how many days in a row had a lesson, counting back from today
	// (or from yesterday, if today has none yet).
	Streak int `json:"streak"`
	// Weeks are the last eight weeks, oldest first.
	Weeks []Week `json:"weeks"`
	// Kinds counts the mistakes of the last eight weeks by kind.
	Kinds map[string]int `json:"kinds"`
	// Reviews summarises the spaced repetition.
	Reviews struct {
		Total   int `json:"total"`
		Due     int `json:"due"`
		Learned int `json:"learned"` // remembered at least three times in a row
	} `json:"reviews"`
}

const progressWeeks = 8

func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func startOfWeek(t time.Time) time.Time {
	d := startOfDay(t)
	return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7)) // back to Monday
}

// Progress computes the numbers shown on the progress screen.
func (m *Memory) Progress(ctx context.Context) (Progress, error) {
	var p Progress
	now := m.now()
	lessons, err := m.store.Lessons(ctx, 5000)
	if err != nil {
		return p, err
	}
	first := startOfWeek(now).AddDate(0, 0, -7*(progressWeeks-1))
	p.Weeks = make([]Week, progressWeeks)
	for i := range p.Weeks {
		p.Weeks[i].Start = first.AddDate(0, 0, 7*i)
	}
	week := func(t time.Time) *Week {
		t = t.In(now.Location())
		if t.Before(first) {
			return nil
		}
		i := int(startOfWeek(t).Sub(first).Hours()/24+0.5) / 7
		if i < 0 || i >= progressWeeks {
			return nil
		}
		return &p.Weeks[i]
	}

	days := map[time.Time]bool{}
	for _, l := range lessons {
		minutes := int(l.EndedAt.Sub(l.StartedAt).Round(time.Minute) / time.Minute)
		p.Lessons++
		p.Minutes += minutes
		p.Turns += l.Turns
		days[startOfDay(l.EndedAt.In(now.Location()))] = true
		if w := week(l.EndedAt); w != nil {
			w.Lessons++
			w.Minutes += minutes
			w.Turns += l.Turns
		}
	}
	day := startOfDay(now)
	if !days[day] {
		day = day.AddDate(0, 0, -1)
	}
	for days[day] {
		p.Streak++
		day = day.AddDate(0, 0, -1)
	}

	all, err := m.store.Mistakes(ctx, time.Time{})
	if err != nil {
		return p, err
	}
	p.Mistakes = len(all)
	p.Kinds = map[string]int{}
	for _, e := range all {
		if w := week(e.At); w != nil {
			w.Mistakes++
			kind := e.Kind
			if kind == "" {
				kind = "outros"
			}
			p.Kinds[kind]++
		}
	}

	reviews, err := m.store.Reviews(ctx)
	if err != nil {
		return p, err
	}
	p.Reviews.Total = len(reviews)
	for _, it := range reviews {
		if !it.DueAt.After(now) {
			p.Reviews.Due++
		}
		if it.Stage >= 3 {
			p.Reviews.Learned++
		}
	}
	return p, nil
}
