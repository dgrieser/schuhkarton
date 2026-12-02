package gallery

import "time"

// contextSettle is how long face names, notes and what people are must stay
// unchanged before the jobs that use them (descriptions, writing into the
// files) look for work again: a round of naming faces makes one pass, not
// one per name. contextSettleMax is the longest wait while changes keep
// coming. The jobs keep to their time windows as always.
var (
	contextSettle    = 2 * time.Minute
	contextSettleMax = 15 * time.Minute
)

// kickContext wakes the descriptions and the writing into the files once
// the changes they read pause.
func (l *Library) kickContext() {
	l.ctxMu.Lock()
	defer l.ctxMu.Unlock()
	now := time.Now()
	if l.ctxFirst.IsZero() {
		l.ctxFirst = now
	}
	wait := min(contextSettle, max(0, l.ctxFirst.Add(contextSettleMax).Sub(now)))
	if l.ctxTimer != nil {
		l.ctxTimer.Stop()
	}
	// a timer that fired but waits for the lock while a newer one is set
	// is no more: only the newest wakes the jobs
	l.ctxGen++
	gen := l.ctxGen
	l.ctxTimer = time.AfterFunc(wait, func() {
		l.ctxMu.Lock()
		if gen != l.ctxGen {
			l.ctxMu.Unlock()
			return
		}
		l.ctxFirst, l.ctxTimer = time.Time{}, nil
		l.ctxMu.Unlock()
		if l.closing.Load() {
			return // looked for at the next start anyway
		}
		l.kickAI()
		l.kickXMP()
	})
}
