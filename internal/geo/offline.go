// Package geo turns positions into place names and place names or addresses
// into positions: offline from the GeoNames list of places with at least
// 1000 inhabitants (cities1000, CC BY 4.0), online through a Nominatim
// service (the public one or an own one).
package geo

import (
	"archive/zip"
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
)

// Levels of place names.
const (
	LevelTown     = "town"     // city, town or village
	LevelDistrict = "district" // also parts of towns
)

// DataFile is the name of the offline data in the data folder.
const DataFile = "cities1000.zip"

// DataURL is where the offline data comes from.
const DataURL = "https://download.geonames.org/export/dump/cities1000.zip"

// Attribution is the credit the offline data asks for.
const Attribution = "GeoNames (geonames.org), CC BY 4.0"

// maxDistKm: farther from every known place, a position has no name
// (the sea, the wilderness).
const maxDistKm = 25

// Place is a named place.
type Place struct {
	Name     string  `json:"name"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	Country  string  `json:"country,omitempty"` // ISO code
	Pop      int     `json:"pop,omitempty"`
	District bool    `json:"district,omitempty"` // a part of a town (GeoNames PPLX)
	Detail   string  `json:"detail,omitempty"`   // more of an address (online search)
}

type cell struct{ lat, lon int16 }

// Offline finds places in the GeoNames list.
type Offline struct {
	places []Place
	folded []string // folded names, for the search
	grid   map[cell][]int32
}

const cellDeg = 0.5

func cellOf(lat, lon float64) cell {
	return cell{int16(math.Floor(lat / cellDeg)), int16(math.Floor(lon / cellDeg))}
}

// skipCodes are feature codes of places that are no places any more
// (historical, abandoned, destroyed) or not really places.
var skipCodes = map[string]bool{"PPLH": true, "PPLQ": true, "PPLW": true, "PPLCH": true, "STLMT": true}

// LoadOffline reads the GeoNames zip (cities1000.zip with cities1000.txt).
func LoadOffline(path string) (*Offline, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, ".txt") {
			r, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer r.Close()
			return ReadOffline(r)
		}
	}
	return nil, errors.New("geo: keine Ortsliste in " + path)
}

// ReadOffline reads GeoNames lines (tab separated: id, name, asciiname,
// alternatenames, lat, lon, feature class, feature code, country, ...,
// population at column 15).
func ReadOffline(r io.Reader) (*Offline, error) {
	o := &Offline{grid: map[cell][]int32{}}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		f := strings.Split(sc.Text(), "\t")
		if len(f) < 15 || f[6] != "P" || skipCodes[f[7]] {
			continue
		}
		lat, err1 := strconv.ParseFloat(f[4], 64)
		lon, err2 := strconv.ParseFloat(f[5], 64)
		if err1 != nil || err2 != nil || f[1] == "" {
			continue
		}
		pop, _ := strconv.Atoi(f[14])
		p := Place{Name: f[1], Lat: lat, Lon: lon, Country: f[8], Pop: pop, District: f[7] == "PPLX"}
		i := int32(len(o.places))
		o.places = append(o.places, p)
		o.folded = append(o.folded, Fold(f[1])+"\x00"+Fold(f[2]))
		c := cellOf(lat, lon)
		o.grid[c] = append(o.grid[c], i)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(o.places) == 0 {
		return nil, errors.New("geo: Ortsliste leer")
	}
	return o, nil
}

// Len is the number of places.
func (o *Offline) Len() int { return len(o.places) }

// distKm is the distance on the earth in km (haversine).
func distKm(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371
	rad := math.Pi / 180
	dLat, dLon := (lat2-lat1)*rad, (lon2-lon1)*rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Asin(math.Sqrt(min(1, a)))
}

// Nearest is the place nearest to a position (parts of towns only at
// LevelDistrict); ok false when none is within maxDistKm.
func (o *Offline) Nearest(lat, lon float64, level string) (Place, bool) {
	c := cellOf(lat, lon)
	best, bestD := -1, math.MaxFloat64
	// the cells around: 0.5° is 55 km north-south, less east-west; three
	// rings cover maxDistKm up to about 70° latitude
	for dl := int16(-1); dl <= 1; dl++ {
		for dn := int16(-3); dn <= 3; dn++ {
			n := c.lon + dn // around the 180th meridian: the cells of the other side
			if n < -360 {
				n += 720
			} else if n >= 360 {
				n -= 720
			}
			for _, i := range o.grid[cell{c.lat + dl, n}] {
				p := &o.places[i]
				if p.District && level != LevelDistrict {
					continue
				}
				if d := distKm(lat, lon, p.Lat, p.Lon); d < bestD {
					best, bestD = int(i), d
				}
			}
		}
	}
	if best < 0 || bestD > maxDistKm {
		return Place{}, false
	}
	return o.places[best], true
}

// Search finds places whose name starts with q (case and accents folded),
// the most inhabitants first.
func (o *Offline) Search(q string, n int) []Place {
	fq := Fold(strings.TrimSpace(q))
	if fq == "" {
		return nil
	}
	lq := strings.ToLower(strings.TrimSpace(q))
	type hit struct {
		i     int
		exact bool
		same  bool // starts with q as written (Lübbecke before Lubbock for lüb)
	}
	var hits []hit
	for i, f := range o.folded {
		match, exact := false, false
		for _, n := range strings.Split(f, "\x00") {
			if strings.HasPrefix(n, fq) {
				match, exact = true, exact || n == fq
			}
		}
		if match {
			hits = append(hits, hit{i, exact, strings.HasPrefix(strings.ToLower(o.places[i].Name), lq)})
		}
	}
	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].exact != hits[b].exact {
			return hits[a].exact
		}
		if hits[a].same != hits[b].same {
			return hits[a].same
		}
		return o.places[hits[a].i].Pop > o.places[hits[b].i].Pop
	})
	if len(hits) > n {
		hits = hits[:n]
	}
	out := make([]Place, 0, len(hits))
	for _, h := range hits {
		out = append(out, o.places[h.i])
	}
	return out
}

// germanNames are the German names of places GeoNames names in English
// (by name and country): big cities, places Germans travel to.
var germanNames = map[string]string{
	"Munich\tDE": "München", "Nuremberg\tDE": "Nürnberg", "Cologne\tDE": "Köln", "Hanover\tDE": "Hannover",
	"Vienna\tAT": "Wien", "Geneva\tCH": "Genf", "Zurich\tCH": "Zürich", "Lucerne\tCH": "Luzern",
	"Rome\tIT": "Rom", "Milan\tIT": "Mailand", "Naples\tIT": "Neapel", "Venice\tIT": "Venedig", "Florence\tIT": "Florenz",
	"Genoa\tIT": "Genua", "Syracuse\tIT": "Syrakus", "Bolzano\tIT": "Bozen", "Merano\tIT": "Meran", "Brixen\tIT": "Brixen",
	"Lisbon\tPT": "Lissabon", "Seville\tES": "Sevilla", "Nice\tFR": "Nizza", "Strasbourg\tFR": "Straßburg",
	"Brussels\tBE": "Brüssel", "Antwerp\tBE": "Antwerpen", "Bruges\tBE": "Brügge", "Ghent\tBE": "Gent", "Liège\tBE": "Lüttich",
	"The Hague\tNL": "Den Haag", "Luxembourg\tLU": "Luxemburg", "Prague\tCZ": "Prag", "Warsaw\tPL": "Warschau",
	"Kraków\tPL": "Krakau", "Gdańsk\tPL": "Danzig", "Copenhagen\tDK": "Kopenhagen", "Gothenburg\tSE": "Göteborg",
	"Athens\tGR": "Athen", "Bucharest\tRO": "Bukarest", "Belgrade\tRS": "Belgrad", "Moscow\tRU": "Moskau",
	"Saint Petersburg\tRU": "Sankt Petersburg", "Kyiv\tUA": "Kiew", "Cairo\tEG": "Kairo", "Marrakesh\tMA": "Marrakesch",
	"Nicosia\tCY": "Nikosia", "New York City\tUS": "New York", "Mexico City\tMX": "Mexiko-Stadt",
}

// Localize gives places the names of a language (de) where GeoNames has
// another; the other name is still found by the search.
func (o *Offline) Localize(lang string) {
	if lang != "de" {
		return
	}
	for i := range o.places {
		p := &o.places[i]
		if n, ok := germanNames[p.Name+"\t"+p.Country]; ok {
			p.Name = n
			o.folded[i] += "\x00" + Fold(n)
		}
	}
}

// foldTable maps letters with accents to plain ones.
var foldTable = map[rune]string{
	'ä': "a", 'á': "a", 'à': "a", 'â': "a", 'ã': "a", 'å': "a", 'æ': "ae", 'ā': "a", 'ą': "a", 'ă': "a",
	'ö': "o", 'ó': "o", 'ò': "o", 'ô': "o", 'õ': "o", 'ø': "o", 'œ': "oe", 'ō': "o", 'ő': "o",
	'ü': "u", 'ú': "u", 'ù': "u", 'û': "u", 'ū': "u", 'ů': "u", 'ű': "u",
	'é': "e", 'è': "e", 'ê': "e", 'ë': "e", 'ē': "e", 'ę': "e", 'ě': "e",
	'í': "i", 'ì': "i", 'î': "i", 'ï': "i", 'ī': "i", 'ı': "i",
	'ç': "c", 'ć': "c", 'č': "c", 'ñ': "n", 'ń': "n", 'ň': "n", 'ß': "ss", 'ý': "y", 'ÿ': "y",
	'š': "s", 'ś': "s", 'ş': "s", 'ž': "z", 'ź': "z", 'ż': "z", 'ł': "l", 'ř': "r", 'ď': "d", 'ť': "t", 'ğ': "g",
}

// Fold lowers s and drops accents (Lübbecke and lubbecke meet; the
// spelling Luebbecke stays its own).
func Fold(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if f, ok := foldTable[r]; ok {
			b.WriteString(f)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// String describes a place for logs.
func (p Place) String() string { return fmt.Sprintf("%s (%.4f, %.4f)", p.Name, p.Lat, p.Lon) }

// Exists tells whether the offline data is in dir.
func Exists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Size() > 0
}
