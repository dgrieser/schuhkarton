package gallery

import (
	"fmt"
	"path"
	"sort"
	"time"
)

// JobKinds are the background jobs whose failures can be listed and tried
// again: descriptions, text recognition, speech recognition, the picture
// check and writing into the files.
var JobKinds = []string{"ai", "ocr", "speech", "check", "xmp"}

// JobFailure is one file a background job failed on.
type JobFailure struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Album  string `json:"album,omitempty"`
	Kind   int    `json:"k"` // 1 photo, 2 video (like the items)
	Why    string `json:"why"`
	At     int64  `json:"at,omitempty"`     // when it failed
	Next   int64  `json:"next,omitempty"`   // when it is tried again by itself (0: on the next pass)
	Stuck  bool   `json:"stuck,omitempty"`  // the share hangs on it (tried again under "Nicht lesbar")
	Detail string `json:"detail,omitempty"` // translation, …
}

// jobOf returns a job and its task by kind (nil when unknown or off).
func (l *Library) jobOf(kind string) (*remoteJob, jobTask, bool) {
	switch kind {
	case "ai":
		return &l.aiJob, l.aiTask(), l.aiJob.client != nil
	case "ocr":
		return &l.ocrJob, l.ocrTask(), l.ocrJob.client != nil
	case "speech":
		return &l.speechJob, l.speechTask(), l.speechJob.client != nil
	case "check":
		return &l.checkJob, l.checkTask(), l.checkJob.client != nil
	case "xmp":
		return &l.xmpJob, l.xmpTask(), l.xmpJob.on
	}
	return nil, jobTask{}, false
}

// failure tells why a job failed on a file ("" when it did not) and when.
func (l *Library) failure(kind string, it *Item) (why, detail string, at int64) {
	key := l.favKey(it)
	switch kind {
	case "ai":
		l.ai.mu.Lock()
		defer l.ai.mu.Unlock()
		if a := l.ai.items[key]; a != nil && a.Err != "" {
			return a.Err, "", a.At
		}
	case "ocr":
		l.ocr.mu.Lock()
		defer l.ocr.mu.Unlock()
		if o := l.ocr.items[key]; o != nil {
			if o.Err != "" {
				return o.Err, "", o.At
			}
			if o.TrErr != "" {
				return o.TrErr, "translation", o.TrAt
			}
		}
	case "speech":
		l.speech.mu.Lock()
		defer l.speech.mu.Unlock()
		if s := l.speech.items[key]; s != nil && s.Err != "" {
			return s.Err, "", s.At
		}
	case "check":
		if ci := l.checkOf(it); ci != nil && ci.Err != "" {
			return ci.Err, "", ci.At
		}
	case "xmp":
		p := l.xmpPlanFor(it)
		sig := p.sig() // a failure of an older plan is no more
		l.xmpMu.Lock()
		defer l.xmpMu.Unlock()
		if f, ok := l.xmpFails[key]; ok && f.sig == sig {
			return f.err, "", f.at.Unix()
		}
	}
	return "", "", 0
}

// JobFailures lists the files a background job failed on, newest failure
// first: why, and when it is tried again by itself.
func (l *Library) JobFailures(kind string) ([]JobFailure, error) {
	_, t, on := l.jobOf(kind)
	if t.eligible == nil {
		return nil, fmt.Errorf("unknown job %q", kind)
	}
	out := []JobFailure{}
	if !on {
		return out, nil
	}
	retry := l.retryFailed()
	if kind == "xmp" {
		retry = xmpRetryFailed
	}
	now := time.Now()
	for _, it := range l.Items() {
		if !t.eligible(it) {
			continue
		}
		handled, failed := t.state(it, now)
		var f JobFailure
		switch {
		case l.blocked(t, it): // the share hangs on it: tried again as unreadable
			if handled && !failed || l.excludedOnPurpose(t, it) {
				continue
			}
			f = JobFailure{Why: "das Netzlaufwerk hängt beim Lesen der Datei", Stuck: true}
		case handled && failed:
			why, detail, at := l.failure(kind, it)
			f = JobFailure{Why: why, Detail: detail, At: at}
			if at > 0 {
				f.Next = time.Unix(at, 0).Add(retry).Unix()
			}
		case !handled:
			// failed long enough ago: due on the next pass, the failure stays until then
			why, detail, at := l.failure(kind, it)
			if why == "" {
				continue
			}
			f = JobFailure{Why: why, Detail: detail, At: at}
		default:
			continue
		}
		if f.Why == "" {
			f.Why = "Fehler"
		}
		f.ID, f.Name, f.Album, f.Kind = it.ID, path.Base(it.Rel), it.Album, int(it.Kind)
		out = append(out, f)
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].At > out[b].At })
	return out, nil
}

// RetryJob forgets the failures of the files (all failed ones without ids)
// so the job tries them again on its next pass, and wakes it. A few picked
// by hand are done at once, also outside the background window. Files the
// share hangs on are not among them: they are tried again as unreadable.
func (l *Library) RetryJob(kind string, ids []string) (int, error) {
	j, t, on := l.jobOf(kind)
	if j == nil {
		return 0, fmt.Errorf("unknown job %q", kind)
	}
	if !on {
		return 0, nil
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	now := time.Now()
	var done []string
	for _, it := range l.Items() {
		if len(want) > 0 && !want[it.ID] || !t.eligible(it) {
			continue
		}
		// failed: recently (waits), or long enough ago (due on the next pass, maybe in hours)
		if handled, failed := t.state(it, now); handled && !failed || l.blocked(t, it) {
			continue
		}
		if l.forgetFailure(kind, it) {
			done = append(done, it.ID)
		}
	}
	if len(done) == 0 {
		return 0, nil
	}
	// the failures forgotten on disk first: a request kept over a restart
	// must not find them and count as done
	if err := l.saveFailures(kind); err != nil {
		l.logf("%s: %v", kind, err)
	}
	// a few picked by hand: now, also outside the window (as asked for by hand elsewhere)
	if ch := map[string]string{"ai": ChAI, "ocr": ChOCR, "speech": ChSpeech}[kind]; ch != "" && len(want) > 0 && len(done) <= 50 {
		l.markUrgent(ch, done)
	} else {
		j.kick()
	}
	return len(done), nil
}

// saveFailures keeps what a job knows of its files.
func (l *Library) saveFailures(kind string) error {
	switch kind {
	case "ai":
		return l.saveAI()
	case "ocr":
		return l.saveOCR()
	case "speech":
		return l.saveSpeech()
	case "check":
		return l.saveCleanup()
	}
	return nil
}

// forgetFailure makes a failed file due again. Records are replaced, not
// changed: readers keep the copy they took under the lock.
func (l *Library) forgetFailure(kind string, it *Item) bool {
	key := l.favKey(it)
	switch kind {
	case "ai":
		l.ai.mu.Lock()
		defer l.ai.mu.Unlock()
		if a := l.ai.items[key]; a != nil && a.Err != "" {
			cp := *a
			cp.At = 0
			l.ai.items[key] = &cp
			l.ai.dirty.Store(true)
			return true
		}
	case "ocr":
		l.ocr.mu.Lock()
		defer l.ocr.mu.Unlock()
		if o := l.ocr.items[key]; o != nil {
			cp := *o
			switch {
			case o.Err != "":
				cp.At = 0
			case o.TrErr != "":
				cp.TrAt = 0
			default:
				return false
			}
			l.ocr.items[key] = &cp
			l.ocr.dirty.Store(true)
			return true
		}
	case "speech":
		l.speech.mu.Lock()
		defer l.speech.mu.Unlock()
		if s := l.speech.items[key]; s != nil && s.Err != "" {
			cp := *s
			cp.At = 0
			l.speech.items[key] = &cp
			l.speech.dirty.Store(true)
			return true
		}
	case "check":
		l.clean.mu.Lock()
		defer l.clean.mu.Unlock()
		if ci := l.clean.check[key]; ci != nil && ci.Err != "" {
			cp := *ci
			cp.At = 0
			l.clean.check[key] = &cp
			l.clean.dirty.Store(true)
			l.clean.ver.Add(1)
			return true
		}
	case "xmp":
		l.xmpMu.Lock()
		defer l.xmpMu.Unlock()
		if _, ok := l.xmpFails[key]; ok {
			delete(l.xmpFails, key)
			return true
		}
	}
	return false
}
