package geo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// PublicNominatim is the public service of OpenStreetMap (at most one
// request per second, a telling User-Agent, results kept).
const PublicNominatim = "https://nominatim.openstreetmap.org"

// Online asks a Nominatim service.
type Online struct {
	URL       string // base, e.g. https://nominatim.openstreetmap.org
	UserAgent string
	Lang      string // accept-language, e.g. de
	Client    *http.Client
	Interval  time.Duration // between requests (default 1.1s)

	mu   sync.Mutex
	last time.Time
}

// wait keeps the requests apart.
func (o *Online) wait(ctx context.Context) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	iv := o.Interval
	if iv <= 0 {
		iv = 1100 * time.Millisecond
	}
	if d := time.Until(o.last.Add(iv)); d > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
		}
	}
	o.last = time.Now()
	return nil
}

func (o *Online) get(ctx context.Context, path string, q url.Values, out any) error {
	if o.URL == "" {
		return errors.New("geo: kein Dienst eingestellt")
	}
	if err := o.wait(ctx); err != nil {
		return err
	}
	q.Set("format", "jsonv2")
	if o.Lang != "" {
		q.Set("accept-language", o.Lang)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(o.URL, "/")+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	ua := o.UserAgent
	if ua == "" {
		ua = "Schuhkarton (+https://github.com/dgrieser/schuhkarton)"
	}
	req.Header.Set("User-Agent", ua)
	c := o.Client
	if c == nil {
		c = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound && path == "/reverse" {
		// nothing there (the sea): an answer, not a failure
		var p nominatimPlace
		json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&p)
		if p.Error == "" {
			p.Error = "Unable to geocode"
		}
		if np, ok := out.(*nominatimPlace); ok {
			*np = p
			return nil
		}
	}
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("geo: %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
}

type nominatimPlace struct {
	Lat         string            `json:"lat"`
	Lon         string            `json:"lon"`
	Name        string            `json:"name"`
	DisplayName string            `json:"display_name"`
	Address     map[string]string `json:"address"`
	Error       string            `json:"error"`
}

// placeName picks the name of the level from a Nominatim address.
func placeName(a map[string]string, level string) string {
	keys := []string{"city", "town", "village", "municipality", "hamlet", "suburb", "county"}
	if level == LevelDistrict {
		keys = []string{"suburb", "city_district", "borough", "quarter", "village", "hamlet", "town", "city", "municipality", "county"}
	}
	for _, k := range keys {
		if v := strings.TrimSpace(a[k]); v != "" {
			return v
		}
	}
	return ""
}

// Reverse names the place at a position; "" without error when the service
// knows none there.
func (o *Online) Reverse(ctx context.Context, lat, lon float64, level string) (string, error) {
	zoom := "14" // a town, its villages
	if level == LevelDistrict {
		zoom = "16"
	}
	var p nominatimPlace
	err := o.get(ctx, "/reverse", url.Values{"lat": {ftoa(lat)}, "lon": {ftoa(lon)}, "zoom": {zoom}, "addressdetails": {"1"}}, &p)
	if err != nil {
		return "", err
	}
	if p.Error != "" { // "Unable to geocode": nothing there
		return "", nil
	}
	return placeName(p.Address, level), nil
}

// Search finds places and addresses for a text.
func (o *Online) Search(ctx context.Context, q string, n int, level string) ([]Place, error) {
	var ps []nominatimPlace
	err := o.get(ctx, "/search", url.Values{"q": {q}, "limit": {strconv.Itoa(n)}, "addressdetails": {"1"}}, &ps)
	if err != nil {
		return nil, err
	}
	out := make([]Place, 0, len(ps))
	for _, p := range ps {
		lat, err1 := strconv.ParseFloat(p.Lat, 64)
		lon, err2 := strconv.ParseFloat(p.Lon, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		name := placeName(p.Address, level)
		if name == "" {
			name = p.Name
		}
		out = append(out, Place{Name: name, Lat: lat, Lon: lon, Country: strings.ToUpper(p.Address["country_code"]), Detail: p.DisplayName})
	}
	return out, nil
}

func ftoa(f float64) string { return strconv.FormatFloat(f, 'f', 6, 64) }

// Cache keeps names found online by position (rounded to about 100 m) and
// level, so the service is asked once per spot.
type Cache struct {
	path   string
	saveMu sync.Mutex // one save at a time (they share the temporary file)
	mu     sync.Mutex
	m      map[string]string
	dirty  bool
}

// CacheKey is the key of a position.
func CacheKey(lat, lon float64, level string) string {
	return fmt.Sprintf("%.3f,%.3f,%s", lat, lon, level)
}

// OpenCache reads the cache file (a missing one is empty).
func OpenCache(path string) *Cache {
	c := &Cache{path: path, m: map[string]string{}}
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &c.m)
	}
	return c
}

// Get returns the name kept for a position and whether one is kept ("" is
// a kept answer: nothing there).
func (c *Cache) Get(lat, lon float64, level string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[CacheKey(lat, lon, level)]
	return v, ok
}

// Put keeps a name.
func (c *Cache) Put(lat, lon float64, level, name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[CacheKey(lat, lon, level)] = name
	c.dirty = true
}

// Len is the number of kept answers.
func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.m)
}

// Save writes the cache when it changed.
func (c *Cache) Save() (err error) {
	c.saveMu.Lock()
	defer c.saveMu.Unlock()
	c.mu.Lock()
	if !c.dirty {
		c.mu.Unlock()
		return nil
	}
	b, err := json.Marshal(c.m)
	c.dirty = false
	c.mu.Unlock()
	defer func() {
		if err != nil { // tried again with the next save
			c.mu.Lock()
			c.dirty = true
			c.mu.Unlock()
		}
	}()
	if err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

// Download fetches the offline data into dir (DataFile), reporting the
// bytes so far and the total (-1: unknown).
func Download(ctx context.Context, dir, userAgent string, progress func(done, total int64)) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, DataURL, nil)
	if err != nil {
		return err
	}
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	resp, err := (&http.Client{Timeout: 10 * time.Minute}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("geo: %s", resp.Status)
	}
	dst := filepath.Join(dir, DataFile)
	f, err := os.CreateTemp(dir, DataFile+".*.part")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	buf := make([]byte, 256<<10)
	var done int64
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				f.Close()
				return err
			}
			done += int64(n)
			if progress != nil {
				progress(done, resp.ContentLength)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			return rerr
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	// check it reads before it replaces the data there
	if _, err := LoadOffline(f.Name()); err != nil {
		return err
	}
	return os.Rename(f.Name(), dst)
}
