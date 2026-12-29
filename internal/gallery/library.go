// Package gallery indexes photo and video folders and produces everything the
// web UI needs: metadata, thumbnails, animated video previews, faces and search.
package gallery

import (
	"compress/gzip"
	"context"
	"crypto/sha1"
	"encoding/gob"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dgrieser/schuhkarton/internal/background"
	"github.com/dgrieser/schuhkarton/internal/helper"
	"github.com/dgrieser/schuhkarton/internal/nasretry"
	"github.com/dgrieser/schuhkarton/internal/video"

	"github.com/dgrieser/schuhkarton/internal/schedule"
)

// Kind distinguishes photos from videos.
type Kind uint8

const (
	Photo Kind = 1
	Video Kind = 2
)

// Root is one folder tree that is served and indexed.
type Root struct {
	Name string
	Path string
}

// Options configure a Library.
type Options struct {
	Presets          []string
	Adaptive         int
	AdaptiveFallback string
	Playback         video.Profile
	PreferCopy       bool
	Roots            []Root
	CacheDir         string
	// AsyncRegroup: faces are grouped again in the background after names
	// change (the server; tools and tests wait for it)
	AsyncRegroup bool
	Exclude      []string // glob patterns matched against file and folder names
	Workers      int

	ExifTool string // path to exiftool; empty: dates from names and folders only

	// RetryFailed is how long a failed description, text or speech
	// recognition waits before it is tried again (0: DefaultRetryFailed).
	RetryFailed time.Duration
	FFmpeg      string // path to ffmpeg; empty: no video thumbnails

	ThumbSize        int  // short edge of grid thumbnails
	PreviewSize      int  // long edge of lightbox previews
	Quality          int  // JPEG quality
	Previews         bool // also pre-generate the large lightbox previews
	VideoPreviews    bool // animated video previews
	VideoPreviewSize int  // their short edge
	PrepareH264      bool // build compatible copies of HEVC videos during the video window
	Transcode        bool // allow browser playback copies
	SlowDecodes      int  // HEIC/AVIF decoded at once where that is slow (see heiftool.go)
	// MaxCache caps the cache folder in bytes (-1: no cap); above it large
	// files move to OverflowDir (see cachetier.go).
	MaxCache    int64
	OverflowDir string

	// IgnoreFolders: no date, place or category from folder names.
	IgnoreFolders bool
	// WriteFiles: admin edits are written into the files (exiftool).
	WriteFiles bool
	// WriteMetadata: descriptions, keywords, texts and names go into the
	// files' XMP (exiftool, xmp.go).
	WriteMetadata bool
	// TrashDays: deleted files leave the trash after this many days (0: never).
	TrashDays int
	// DocFolders: files below folders with these names are documents.
	DocFolders []string

	Faces  FaceOptions
	AI     AIOptions     // descriptions by a vision language model; empty Model: off
	OCR    OCROptions    // text recognition; empty Model or Scope: off
	Speech SpeechOptions // speech recognition in videos; empty Model: off
	Geo    GeoOptions    // place names from positions (geo.go)
	Dupes  DupeOptions   // the search for duplicates
	// Cleanup: what counts as a small photo (cleanup.go)
	Cleanup CleanupOptions
	// Window: the background work (thumbnails, faces, remote jobs, metadata,
	// duplicates, import) runs only inside it; zero: any time.
	Window schedule.Window
	// Rules file the files into folders by their metadata (none: nothing moves).
	Rules RuleSet
	// Import is a folder that empties itself into the library.
	Import ImportOptions
}

// FaceOptions configure face detection.
type FaceOptions struct {
	Mode             string // "off", "local" (Python here) or "remote" (face container)
	URL, Token       string // remote
	Workers          int
	MinScore         float64
	ClusterThreshold float64
	NamedThreshold   float64
	// similarity a second face of one person in one picture needs (a collage)
	SamePhotoThreshold float64
	Python             string // local
	ModelsDir          string // local
}

// Face is one detected face. Box coordinates are relative (0..1) to the
// oriented image.
type Face struct {
	X, Y, W, H float32
	Score      float32
	Emb        []float32 // normalized SFace embedding, nil without recognition model
	Person     string    // filled by clustering
	Manual     bool      // drawn by hand (facemanual.go)
	T          float32   // video: the second the face was found or marked at
	// hand-marked faces get their embedding in the background (manualEmbLoop):
	// EmbTry is when it was last looked for (unix seconds, 0: not yet), NoEmb
	// that the face service found no face in the box (so there is none)
	EmbTry int64
	NoEmb  bool
	// Emb2 is the second system's embedding of the face (AuraFace, 512-d),
	// kept as signed bytes: only its direction counts (cos2). NoEmb2: the
	// face service has that system, and found nothing to embed here.
	Emb2   []int8
	NoEmb2 bool
	// Src: found by the second search ("yunet+retina", "retina", "yunet-low") or a box
	// drawn by hand that was embedded as it is ("box"); "" the main search.
	// Hint: a face of the second search taken in because the second system
	// knew the person; it joins that person unless said not to be.
	Src  string
	Hint string
	// OK: approved by hand, the face stays as it is when faces are found
	// again (faceapprove.go)
	OK bool
	// NotDup: put aside as found twice, and that was undone: never taken
	// for a face found twice again. Twin: put aside (no face) as found twice,
	// automatically, not by somebody (facedupes.go)
	NotDup bool
	Twin   bool
	TwinID string // which putting aside (history), to undo only that one
	// Missing: put aside as no face because a search did not find it again
	Missing bool
}

// Item is one photo or video.
type Item struct {
	ID       string
	Root     int    // index into Options.Roots, resolved from RootName on load
	RootName string // name of the root, persisted
	Rel      string // slash separated, relative to the root
	Kind     Kind
	Size     int64
	MTime    int64
	Format   string // extension by the content when the name says another format (format.go)
	// Added: when the file came into the library (unix seconds), by the
	// import folder or found new by a scan; 0: before this was recorded
	Added int64
	// Imported: the file came in by the import folder
	Imported bool
	// Reenc: whether the file was looked at for re-encoding (reencode.go)
	Reenc int8

	Taken     int64 // wall-clock time of capture, stored as if it were UTC
	TakenSrc  string
	MetaTaken int64   // capture time from the metadata alone
	W, H      int     // oriented pixel size
	Aspect    float64 // width/height of what is displayed (corrected by thumbnails)
	Orient    int

	GPS      bool
	Lat, Lon float64
	Alt      float64

	Make, Model, Lens, Software string
	FNumber, Focal              float64
	Exposure                    float64
	ISO                         int
	Duration                    float64
	Codec                       string
	// DurProbed: ffmpeg was asked for the length of a video exiftool gave
	// none (probeDurations); not asked again until the file changes
	DurProbed bool
	// Damaged: what is wrong with a video no length could be read of (damaged.go:
	// DamageTruncated, DamageNoIndex), "" when nothing; DamageChecked: looked at
	Damaged       string
	DamageChecked bool

	Desc     string
	Keywords []string

	Album    string // folder relative to the root
	Place    string // place from a "MM Monat Ort" folder, XMP City or an edit
	Category string // category from a collection like Dokumente/<Jahr>/<MM Monat Kategorie>, XMP or an edit

	MetaPlace    string // XMP-photoshop:City
	MetaCategory string // XMP-photoshop:Category
	Rot          int    // extra clockwise rotation by an admin (0, 90, 180, 270), applied to thumbnails
	// Crop: the part shown (crop.go), after Rot; faces are relative to it,
	// W and H stay the size of the whole photo, Aspect is the part's
	Crop Crop

	LiveVideo string // photo: id of the Live Photo video
	LivePhoto string // video: id of the photo it belongs to (hidden in grids)

	MetaDone  bool
	MetaSig   string     // XMP-schuhkarton:Sig of the file: what Schuhkarton wrote into it (xmp.go)
	MetaFaces []MetaFace // named faces read from the file that no detected face took over yet
	FacesDone bool
	Faces     []Face
	// Extra: faces only the second search found, kept aside (not shown, not
	// grouped) until the second system knows whose they are (faces2.go).
	// FaceGen: what the faces were looked for with (faceGen bits).
	Extra   []Face
	FaceGen uint8
	// FacesOK: all faces approved by hand, also none (faceapprove.go);
	// FaceRedo: the faces are found again (RethinkFaces).
	FacesOK  bool
	FaceRedo bool

	key string // cache key, derived from path, size and mtime
	// dateBase: the date by folder or file time (dateBaseSrc) that a date
	// from the numbered files around replaces (dates.go); dateYearOnly: the
	// folder names only the year
	dateBase     int64
	dateBaseSrc  string
	dateYearOnly bool
	// placeFolder: the place is the folder's name (not metadata, not an edit)
	placeFolder    bool
	placeCleared   bool
	includedPlaces []string
}

// Key identifies the cached derivatives of this exact file version.
func (it *Item) Key() string { return it.key }

// Status reports background progress for the UI.
type Status struct {
	Phase string `json:"phase"`
	// Window is the background time window ("23:00–05:00", empty: any
	// time); while it is closed, WindowNext is the unix time it opens.
	Window     string `json:"window,omitempty"`
	WindowNext int64  `json:"windowNext,omitempty"`
	// WindowWait: the kinds of work (schedule.Job…) whose window is closed
	// beyond the next general opening, with the unix time it opens
	// (0: no window ahead allows it).
	WindowWait map[string]int64 `json:"windowWait,omitempty"`
	// Windows: the rules and one-time windows, each with the kinds of work
	// it allows
	Windows        []schedule.Part `json:"windows,omitempty"`
	Rotations      int             `json:"rotations,omitempty"`
	Ops            int             `json:"ops,omitempty"` // work accounts asked for, not done yet
	Photos         int             `json:"photos"`
	Videos         int             `json:"videos"`
	Meta           int64           `json:"meta"`
	MetaTodo       int64           `json:"metaTodo"`
	Thumbs         int64           `json:"thumbs"`
	Posters        int64           `json:"posters"`
	Previews       int64           `json:"previews"`
	PreparedVideos int64           `json:"preparedVideos,omitempty"`
	PrepareTotal   int64           `json:"prepareTotal,omitempty"`
	PrepareFailed  int64           `json:"prepareFailed,omitempty"`

	// ThumbFail and PreviewFail count files whose thumbnail or video preview
	// could not be made (broken files); the UI counts them as done.
	ThumbFail   int64  `json:"thumbFail"`
	PreviewFail int64  `json:"previewFail"`
	Faces       int64  `json:"faces"`
	FaceTodo    int64  `json:"faceTodo"`
	People      int    `json:"people"`
	FaceMode    string `json:"faceMode"`
	FaceOK      bool   `json:"faceDetection"`
	FaceRec     bool   `json:"faceRecognition"`
	FaceErr     string `json:"faceError,omitempty"`
	Scanned     int64  `json:"scanned"`
	Errors      int64  `json:"errors"`
	// AI descriptions: mode off|on, progress, and why the job stopped.
	AIMode   string `json:"aiMode"`
	AIDone   int64  `json:"aiDone"`
	AITodo   int64  `json:"aiTodo"`
	AIFail   int64  `json:"aiFail"`
	AITokens int64  `json:"aiTokens,omitempty"`
	AIError  string `json:"aiError,omitempty"`
	// AIPaused: unix time the job waits until after a busy service (rate
	// limit, 5xx); AIError then says why. AIRate: files per hour lately.
	AIPaused int64   `json:"aiPausedUntil,omitempty"`
	AIRate   float64 `json:"aiRate,omitempty"`
	// Text recognition: mode off|documents|all, progress like AI*.
	OCRMode   string  `json:"ocrMode"`
	OCRDone   int64   `json:"ocrDone"`
	OCRTodo   int64   `json:"ocrTodo"`
	OCRFail   int64   `json:"ocrFail"`
	OCRTokens int64   `json:"ocrTokens,omitempty"`
	OCRError  string  `json:"ocrError,omitempty"`
	OCRPaused int64   `json:"ocrPausedUntil,omitempty"`
	OCRRate   float64 `json:"ocrRate,omitempty"`
	// Speech recognition in videos and Live Photos, progress like AI*.
	SpeechOn     bool    `json:"speechOn"`
	SpeechDone   int64   `json:"speechDone"`
	SpeechTodo   int64   `json:"speechTodo"`
	SpeechFail   int64   `json:"speechFail"`
	SpeechError  string  `json:"speechError,omitempty"`
	SpeechPaused int64   `json:"speechPausedUntil,omitempty"`
	SpeechRate   float64 `json:"speechRate,omitempty"`
	// Place names asked of an online service, progress like AI*.
	GeoOn     bool    `json:"geoOn"`
	GeoDone   int64   `json:"geoDone"`
	GeoTodo   int64   `json:"geoTodo"`
	GeoFail   int64   `json:"geoFail"`
	GeoError  string  `json:"geoError,omitempty"`
	GeoPaused int64   `json:"geoPausedUntil,omitempty"`
	GeoRate   float64 `json:"geoRate,omitempty"`
	// Writing what Schuhkarton knows into the files' metadata.
	XMPOn    bool    `json:"xmpOn"`
	XMPDone  int64   `json:"xmpDone"`
	XMPTodo  int64   `json:"xmpTodo"`
	XMPFail  int64   `json:"xmpFail"`
	XMPError string  `json:"xmpError,omitempty"`
	XMPRate  float64 `json:"xmpRate,omitempty"`
	// Whole-photo date suggestions have a smaller queue than the stamp scan.
	DateOn     bool    `json:"dateOn,omitempty"`
	DateReady  bool    `json:"dateReady,omitempty"`
	DateDone   int64   `json:"dateDone"`
	DateTodo   int64   `json:"dateTodo"`
	DateFail   int64   `json:"dateFail,omitempty"`
	DateError  string  `json:"dateError,omitempty"`
	DatePaused int64   `json:"datePausedUntil,omitempty"`
	DateRate   float64 `json:"dateRate,omitempty"`
	// The picture check (cleanup.go), progress like AI*.
	CheckOn     bool    `json:"checkOn"`
	CheckDone   int64   `json:"checkDone"`
	CheckTodo   int64   `json:"checkTodo"`
	CheckFail   int64   `json:"checkFail"`
	CheckError  string  `json:"checkError,omitempty"`
	CheckPaused int64   `json:"checkPausedUntil,omitempty"`
	CheckRate   float64 `json:"checkRate,omitempty"`
	// Duplicates: hashed photos of all, and the groups found.
	DupeMode   string `json:"dupeMode"`
	DupeDone   int64  `json:"dupeDone"`
	DupeTodo   int64  `json:"dupeTodo"`
	DupeGroups int64  `json:"dupeGroups"`
	// Filing rules: files moved into their folders in the background.
	RulesRunning bool  `json:"rulesRunning"`
	RulesDone    int64 `json:"rulesDone"`
	RulesTodo    int64 `json:"rulesTodo"`
	RulesFail    int64 `json:"rulesFail"`
	// Offline lists library folders the last scan could not read (their
	// files stay as they were).
	Offline []string `json:"offline,omitempty"`
	// Unreadable lists files the share hangs on, left out of the background
	// work, the backup and the viewer (for admins only).
	Unreadable []UnreadableFile `json:"unreadable,omitempty"`
	// Import folder (nil without one).
	Import     *ImportStatus `json:"import,omitempty"`
	RulesError string        `json:"rulesError,omitempty"`
	Version    int64         `json:"version"`
}

// Library holds the index and the background workers.
type Library struct {
	opt Options

	mu             sync.RWMutex
	items          []*Item // sorted by Taken, newest first
	photos, videos int     // counts of visible media in items, under mu
	byID           map[string]*Item

	version  atomic.Int64
	scanning atomic.Bool
	scanDiff *itemDiff // changes to the list while a scan runs (scandiff.go); under mu
	// listMu: held from reading the list to setting the changed one, so two
	// such changes (a scan's end among them) do not undo each other
	listMu       sync.Mutex
	documentDirs sync.Map // documentDir -> bool, for the lifetime of this configuration
	// faceScans: one face search per photo at a time (item id -> chan struct{}, size 1)
	faceScans sync.Map
	scans     atomic.Int64 // scans started, so work running beside one can tell

	cnt struct {
		preparedVideos, prepareTotal, prepareFailed                                 atomic.Int64
		meta, metaTodo, thumbs, posters, previews, faces, faceTodo, scanned, errors atomic.Int64
		thumbFail, previewFail                                                      atomic.Int64 // files without a thumbnail / preview (broken)
	}
	phase atomic.Value // string

	favMu sync.Mutex
	favs  map[string]map[string]bool // user -> root name + "/" + rel

	events    eventStore
	people    *peopleStore
	search    searchIndex
	ai        aiStore
	aiJob     remoteJob
	stampJob  remoteJob
	dates     dateProgress
	ocr       ocrStore
	ocrJob    remoteJob
	ocrTr     *aiClient // translates recognized texts (nil: they are not)
	speech    speechStore
	speechJob remoteJob
	xmpJob    remoteJob
	geo       geoStore
	geoJob    remoteJob   // asks the online service for place names
	exifCfg   string      // exiftool config with the XMP-schuhkarton tags ("" without)
	xmpMu     sync.Mutex  // xmpIdle, xmpFails
	xmpIdle   []*exifTool // exiftool processes for writing, between files
	xmpFails  map[string]xmpFailure
	xmpSoon   atomic.Bool // a pass is due in a minute
	tiers     cacheTiers
	dupe      dupeStore
	marks     markStore // guarded by favMu
	notes     noteStore
	clean     cleanupStore  // picture checks and cleanup decisions (cleanup.go)
	checkJob  remoteJob     // the picture check: turned the wrong way, documents
	kindWake  chan struct{} // guess what named people are (personinfo.go)

	opMu          sync.Mutex // one admin operation (edit, rotate, move, trash) at a time
	rules         atomic.Pointer[compiledRules]
	rulesJob      rulesJob
	importJob     importJob
	reencJob      reencodeJob
	copyHash      copyHashes    // SHA-256 of files compared for equal copies (import, re-encode)
	prio          prioGate      // thumbnails first, then videos, then the rest (priority.go)
	importWaiting atomic.Value  // map[int64]map[string]bool: size, SHA-256 of import files waiting for an equal one
	manualEmb     chan struct{} // wakes manualEmbLoop: a face was marked by hand
	freshEmb      sync.Map      // FaceRef keys of faces just marked: looked at outside the window too
	cropsRedone   sync.Map      // FaceRef keys whose crop redoManualCrops made again in this run
	suggestEmb    sync.Map      // drawn box -> suggestedEmb: the embedding the name suggestions found, for AddFace
	promotedAt    atomic.Int64  // when promoteExtras last looked (unix seconds)
	promoteNow    atomic.Bool   // a face was named: promoteExtras looks at once
	extrasNew     atomic.Bool   // a scan found faces of the second search
	rematching    atomic.Bool   // RematchNames runs
	scannedOnce   atomic.Bool   // the first scan is through
	firstScan     chan struct{} // closed when the first scan is through
	firstOnce     sync.Once
	formatsKnown  atomic.Bool  // every item's format was checked by its content (format.go)
	aiSoon        atomic.Bool  // descriptions start again shortly (video.go)
	offline       atomic.Value // []string: library folders the last scan could not read
	rootDev       rootDevices  // device each library folder had its files on
	virtual       atomic.Pointer[[]VirtualPlace]
	editGen       atomic.Int64 // counts metadata edits, so plans notice them
	closing       atomic.Bool  // Close has begun: no new filing runs
	// rulesChunkHook runs before each chunk of a filing run (tests only)
	rulesChunkHook func(start int)
	editSaveMu     sync.Mutex
	editMu         sync.Mutex           // guards edits
	edits          map[string]*Override // root name + "/" + rel -> admin edits
	hist           *history             // changes of the last days, to look at and undo
	ops            *opQueue             // work accounts asked for, in the background (ops.go)
	opsOn          atomic.Bool          // the queue runs (Start); else work is done right when asked
	pins           recogPins            // results an undo put back (history.go)
	recogPub       sync.Mutex           // a recognized result is stored and searched in one step (history.go)
	trashMu        sync.Mutex
	trash          []*TrashEntry

	faces faceBackend  // nil when face detection is off
	local *helper.Pool // Python helper for formats Go cannot decode (mode local)
	media *mediaGen

	saveMu   sync.Mutex
	dirty    atomic.Bool
	lastSave atomic.Int64 // unix ns of the last index save
	// one pending save (scheduleSave)
	saveTimerMu sync.Mutex
	saveTimer   *time.Timer
	saveAt      time.Time
	saveGen     int
	// reclusterSoon: a run is queued; one runs at a time; regroupAsk: when
	// it was last asked for (unix nanoseconds)
	reclusterQueued atomic.Bool
	regroupAsk      atomic.Int64
	// kickContext: the pending wake-up of the jobs that use names, notes and
	// what people are, and when the first change it waits for came
	ctxMu        sync.Mutex
	ctxTimer     *time.Timer
	ctxFirst     time.Time
	ctxGen       uint64 // the newest timer
	quizMu       sync.Mutex
	quizRank     *quizRanking // see quizApprove
	quizRanking  atomic.Bool  // a ranking is being made in the background
	reclusterRun sync.Mutex
	lock         *os.File

	Visitors background.Visitors

	bgCtx  context.Context // set by Start before serving; also used by queued edits
	frames frameStore      // the kept frames of video faces (faceframes.go)
	stopBG context.CancelFunc
	bg     sync.WaitGroup
}

const indexVersion = 3

type indexFile struct {
	Version int
	Items   []*Item
	Formats bool // the formats of all items were checked (Item.Format)
	// VideoSidecars: the metadata of videos goes beside them (xmpInPlace).
	// An older index has it in some videos: written again, into a sidecar.
	VideoSidecars bool
}

// Open loads a cached index (if any) and prepares the library. Call Scan
// afterwards to bring it up to date.
func Open(opt Options) (*Library, error) {
	if len(opt.Roots) == 0 {
		return nil, errors.New("no folders to serve")
	}
	opt = withDefaults(opt)
	setSlowDecodes(opt.SlowDecodes)
	setToolDir(opt.CacheDir) // the bundled heif-dec is unpacked there
	if opt.OverflowDir == "" {
		opt.MaxCache = -1
	}
	for _, d := range []string{"", "thumbs", "faces"} {
		if err := os.MkdirAll(filepath.Join(opt.CacheDir, d), 0o755); err != nil {
			return nil, err
		}
	}
	// the cache holds everybody's faces, names and notes: not for the
	// other users of this machine
	if fi, err := os.Stat(opt.CacheDir); err == nil && runtime.GOOS != "windows" && fi.Mode().Perm()&0o007 != 0 {
		os.Chmod(opt.CacheDir, fi.Mode().Perm()&^0o007)
	}
	// one process per cache: two would overwrite each other's index
	lf, err := lockCache(filepath.Join(opt.CacheDir, "lock"))
	if err != nil {
		return nil, fmt.Errorf("der Cache %s wird schon von einem anderen schuhkarton-Prozess benutzt", opt.CacheDir)
	}
	l := &Library{opt: opt, byID: map[string]*Item{}, favs: map[string]map[string]bool{}, lock: lf}
	// files the share hangs on, for this process (the backup too)
	nasretry.LoadUnreadable(filepath.Join(opt.CacheDir, "unreadable.json"))
	l.phase.Store("bereit")
	switch opt.Faces.Mode {
	case "local":
		l.local = helper.New(helper.Options{Python: opt.Faces.Python, ScriptDir: opt.CacheDir,
			Models: modelDirs(opt), Size: opt.Faces.Workers, MinScore: opt.Faces.MinScore})
		l.faces = &localFaces{pool: l.local}
	case "remote":
		rf := newRemoteFaces(opt.Faces.URL, opt.Faces.Token)
		rf.onUp = func() { l.media.kick(); l.kickManualEmb() }
		l.faces = rf
	}
	l.media = newMediaGen(l)
	l.loadAI()
	if opt.AI.Model != "" && opt.AI.URL != "" {
		l.aiJob.client = newAIClient(opt.AI)
		l.aiJob.wake = make(chan struct{}, 1)
		l.aiJob.urgentWake = make(chan struct{}, 1)
		l.aiJob.name, l.aiJob.kind = "descriptions", schedule.JobAI
		// the picture check asks the same model, in the same window
		l.checkJob.client = newAIClient(opt.AI)
		l.stampJob.client = l.checkJob.client
		l.stampJob.wake = make(chan struct{}, 1)
		l.stampJob.name, l.stampJob.kind = "date stamps", schedule.JobDates
		l.checkJob.wake = make(chan struct{}, 1)
		l.checkJob.urgentWake = make(chan struct{}, 1)
		l.checkJob.name, l.checkJob.kind = "picture check", schedule.JobAI
		l.kindWake = make(chan struct{}, 1)
	}
	l.loadCleanup()
	l.initGeo()
	l.loadOCR()
	if o := opt.OCR; o.Model != "" && o.URL != "" && (o.Scope == "documents" || o.Scope == "all") {
		l.ocrJob.client = newAIClient(AIOptions{URL: o.URL, Key: o.Key, Model: o.Model, Workers: o.Workers})
		l.ocrJob.wake = make(chan struct{}, 1)
		l.ocrJob.urgentWake = make(chan struct{}, 1)
		l.ocrJob.name, l.ocrJob.kind = "text recognition", schedule.JobOCR
		if o.Translate != "" {
			l.ocrTr = newAIClient(AIOptions{URL: o.URL, Key: o.Key, Model: o.Translate, Languages: o.Languages})
			if len(l.ocrTr.trLangs()) == 0 {
				l.ocrTr = nil
			} else {
				l.ocrTr.http.Timeout = 10 * time.Minute // two translations of a long page
			}
		}
	}
	l.loadSpeech()
	if o := opt.Speech; o.Model != "" && o.URL != "" {
		l.speechJob.client = newAIClient(AIOptions{URL: o.URL, Key: o.Key, Model: o.Model, Workers: o.Workers})
		l.speechJob.wake = make(chan struct{}, 1)
		l.speechJob.urgentWake = make(chan struct{}, 1)
		l.speechJob.name, l.speechJob.kind = "speech recognition", schedule.JobSpeech
	}
	l.xmpFails = map[string]xmpFailure{}
	if opt.ExifTool != "" {
		l.writeExifConfig()
	}
	if opt.WriteMetadata && opt.ExifTool != "" && l.exifCfg != "" {
		l.xmpJob.on = true
		l.xmpJob.wake = make(chan struct{}, 1)
		l.xmpJob.name, l.xmpJob.kind = "metadata", schedule.JobMetadata
	}
	l.people = newPeopleStore(filepath.Join(opt.CacheDir, "people.json"), opt.Faces.ClusterThreshold, opt.Faces.NamedThreshold, opt.Faces.SamePhotoThreshold)
	l.people.lazy = newLazyWrite("people.json", pageDelay, l.people.writeNow, l.logf)
	l.copyHash.open(filepath.Join(opt.CacheDir, "copyhash.gob.gz"), l.logf)
	l.importJob.wake = make(chan struct{}, 1)
	l.reencJob.wake = make(chan struct{}, 1)
	l.manualEmb = make(chan struct{}, 1)
	l.tiers.wake = make(chan struct{}, 1)
	l.tiers.lookups = make(chan struct{}, maxTier2Lookups)
	if opt.OverflowDir != "" {
		l.tiers.back = make(chan [2]string, 32)
	}
	l.loadEdits()
	l.loadVirtualPlaces()
	if err := l.SetRules(opt.Rules); err != nil {
		l.logf("Regeln ausgeschaltet: %v", err)
	}
	l.loadTrash()
	l.hist = newHistory(opt.CacheDir, opt.TrashDays)
	l.ops = newOpQueue(opt.CacheDir)
	l.firstScan = make(chan struct{})
	l.loadUrgent() // asked for by hand before a restart: right away
	l.loadDupes()
	l.loadMarks()
	l.loadNotes()
	l.loadIndex()
	l.loadFavs()
	l.loadEvents()
	l.recluster()
	return l, nil
}

// Close stops helpers and writes pending state.
func (l *Library) Close() {
	l.rulesJob.mu.Lock()
	l.closing.Store(true)
	l.rulesJob.mu.Unlock()
	if l.stopBG != nil {
		l.stopBG()
	}
	done := make(chan struct{})
	go func() { l.bg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		l.logf("background jobs still running, closing anyway")
	}
	l.saveIndex()
	if l.geo.cache != nil {
		if err := l.geo.cache.Save(); err != nil {
			l.logf("place names: %v", err)
		}
	}
	if err := l.people.lazy.flushStop(); err != nil {
		l.logf("people.json: %v", err)
	}
	if err := l.copyHash.close(); err != nil {
		l.logf("copyhash: %v", err)
	}
	if l.opt.Import.Dir != "" {
		l.importJob.dirty.Store(true) // filing may have moved imported files after the import loop stopped
		l.saveImportStems()
	}
	if err := l.saveSpeech(); err != nil {
		l.logf("%v", err)
	}
	l.closeXMPTools()
	if err := l.saveAI(); err != nil {
		l.logf("%v", err)
	}
	if err := l.saveOCR(); err != nil {
		l.logf("%v", err)
	}
	if err := l.saveCleanup(); err != nil {
		l.logf("%v", err)
	}
	if err := l.saveDupes(); err != nil {
		l.logf("dupes.json: %v", err)
	}
	if l.local != nil {
		l.local.Close()
	}
	l.lock.Close()
}

func withDefaults(o Options) Options {
	if o.Import.Every <= 0 {
		o.Import.Every = 15 * time.Second
	}
	if o.Import.Settle <= 0 {
		o.Import.Settle = 5 * time.Second
	}
	if o.Import.Root < 0 || o.Import.Root >= len(o.Roots) {
		o.Import.Root = 0
	}
	if len(o.Roots) == 0 {
		o.Import.Dir = ""
	}
	o.Workers = max(1, o.Workers)
	if o.ThumbSize <= 0 {
		o.ThumbSize = 360
	}
	if o.PreviewSize <= 0 {
		o.PreviewSize = 2048
	}
	if o.Quality <= 0 || o.Quality > 100 {
		o.Quality = 82
	}
	if o.VideoPreviewSize <= 0 {
		o.VideoPreviewSize = 240
	}
	if o.Faces.Mode == "" {
		o.Faces.Mode = "off"
	}
	o.Faces.Workers = max(1, o.Faces.Workers)
	if o.Faces.MinScore <= 0 {
		o.Faces.MinScore = 0.86
	}
	if o.Faces.ClusterThreshold <= 0 {
		o.Faces.ClusterThreshold = 0.48
	}
	if o.Faces.NamedThreshold <= 0 {
		o.Faces.NamedThreshold = 0.42
	}
	if o.Faces.SamePhotoThreshold <= 0 {
		o.Faces.SamePhotoThreshold = 0.75
	}
	return o
}

// modelDirs lists where the face models are looked up.
func modelDirs(o Options) []string {
	dirs := []string{o.Faces.ModelsDir, filepath.Join(o.CacheDir, "models")}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".cache/picture-organizer"))
	}
	return dirs
}

// FaceStatus reports the face backend.
func (l *Library) FaceStatus() FaceInfo {
	if l.faces == nil {
		return FaceInfo{Mode: "off"}
	}
	return l.faces.probe()
}

func (l *Library) logf(format string, args ...any) { log.Printf(format, args...) }

// Options returns the configuration.
func (l *Library) Options() Options { return l.opt }

// Version changes whenever items, favorites or people change.
func (l *Library) Version() int64 { return l.version.Load() }

func (l *Library) bump() { l.version.Add(1) }

// Items returns the items newest first. The slice must not be modified.
func (l *Library) Items() []*Item {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.items
}

func (l *Library) allItems() []*Item { return l.Items() }

// Get returns one item.
func (l *Library) Get(id string) *Item {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.byID[id]
}

// window is the background window of one kind of work (schedule.Job…).
func (l *Library) window(job string) schedule.Window { return l.opt.Window.For(job) }

// Path returns the absolute file path of an item.
func (l *Library) Path(it *Item) string {
	return filepath.Join(l.opt.Roots[it.Root].Path, filepath.FromSlash(it.Rel))
}

// RootName returns the display name of the item's root.
func (l *Library) RootName(it *Item) string { return l.opt.Roots[it.Root].Name }

// Status returns progress counters.
func (l *Library) Status() Status {
	s := Status{
		Phase:          l.phase.Load().(string),
		Meta:           l.cnt.meta.Load(),
		MetaTodo:       l.cnt.metaTodo.Load(),
		Thumbs:         l.cnt.thumbs.Load(),
		Posters:        l.cnt.posters.Load(),
		Previews:       l.cnt.previews.Load(),
		PreparedVideos: l.cnt.preparedVideos.Load(),
		PrepareTotal:   l.cnt.prepareTotal.Load(),
		PrepareFailed:  l.cnt.prepareFailed.Load(),
		ThumbFail:      l.cnt.thumbFail.Load(),
		PreviewFail:    l.cnt.previewFail.Load(),
		Faces:          l.cnt.faces.Load(),
		FaceTodo:       l.cnt.faceTodo.Load(),
		Scanned:        l.cnt.scanned.Load(),
		Errors:         l.cnt.errors.Load(),
		Version:        l.Version(),
	}
	if w := l.opt.Window; !w.Any() {
		now := time.Now()
		s.Window = w.TextAt(now)
		s.Windows = w.PartsAt(now)
		if !w.Open(now) {
			s.WindowNext = w.Next(now).Unix()
		}
		for _, j := range schedule.Jobs {
			jw := w.For(j.Key)
			if jw.Open(now) {
				continue
			}
			var at int64
			if n := jw.Next(now); !n.IsZero() {
				at = n.Unix()
				if at == s.WindowNext {
					continue // the general reopening time already covers this job
				}
			}
			if s.WindowWait == nil {
				s.WindowWait = map[string]int64{}
			}
			s.WindowWait[j.Key] = at
		}
	}
	s.DupeMode = "on"
	if l.opt.Dupes.Off {
		s.DupeMode = "off"
	}
	s.DupeDone, s.DupeTodo, s.DupeGroups = l.dupe.done.Load(), l.dupe.todo.Load(), l.dupe.nGrp.Load()
	s.RulesRunning, s.RulesDone, s.RulesTodo = l.rulesJob.running.Load(), l.rulesJob.done.Load(), l.rulesJob.todo.Load()
	s.Ops = l.OpsWaiting()
	s.Rotations = len(l.pendingTurns())
	s.RulesFail = l.rulesJob.fail.Load()
	s.Import = l.ImportInfo()
	s.Offline, _ = l.offline.Load().([]string)
	s.Unreadable = l.unreadableList()
	s.RulesError, _ = l.rulesJob.lastErr.Load().(string)
	fs := l.FaceStatus()
	s.FaceMode, s.FaceOK, s.FaceRec, s.FaceErr = fs.Mode, fs.Detection, fs.Recognition, fs.Error
	l.mu.RLock()
	s.Photos, s.Videos = l.photos, l.videos
	l.mu.RUnlock()
	s.People = l.people.count()
	s.AIMode = "off"
	if l.aiJob.client != nil {
		s.AIMode = "on"
		s.AIDone, s.AITodo, s.AIFail, s.AITokens = l.aiJob.done.Load(), l.aiJob.todo.Load(), l.aiJob.fail.Load(), l.aiJob.tokens.Load()
		s.AIError, _ = l.aiJob.err.Load().(string)
		s.AIPaused = l.aiJob.paused.Load()
		s.AIRate = l.aiJob.rate.perHour(time.Now())
	}
	if j := &l.geoJob; j.on {
		s.GeoOn = true
		s.GeoDone, s.GeoTodo, s.GeoFail = j.done.Load(), j.todo.Load(), j.fail.Load()
		s.GeoError, _ = j.err.Load().(string)
		s.GeoPaused = j.paused.Load()
		s.GeoRate = j.rate.perHour(time.Now())
	}
	s.OCRMode = "off"
	if j := &l.ocrJob; j.client != nil {
		s.OCRMode = l.opt.OCR.Scope
		s.OCRDone, s.OCRTodo, s.OCRFail, s.OCRTokens = j.done.Load(), j.todo.Load(), j.fail.Load(), j.tokens.Load()
		s.OCRError, _ = j.err.Load().(string)
		s.OCRPaused = j.paused.Load()
		s.OCRRate = j.rate.perHour(time.Now())
	}
	if j := &l.speechJob; j.client != nil {
		s.SpeechOn = true
		s.SpeechDone, s.SpeechTodo, s.SpeechFail = j.done.Load(), j.todo.Load(), j.fail.Load()
		s.SpeechError, _ = j.err.Load().(string)
		s.SpeechPaused = j.paused.Load()
		s.SpeechRate = j.rate.perHour(time.Now())
	}
	if j := &l.stampJob; j.client != nil {
		p := &l.dates
		p.mu.Lock()
		s.DateOn, s.DateReady = true, p.ready
		s.DateTodo, s.DateDone, s.DateFail = p.total, p.done, p.failed
		p.mu.Unlock()
		if s.DateDone < s.DateTodo {
			s.DateError, _ = j.err.Load().(string)
			s.DatePaused = j.paused.Load()
			s.DateRate = p.rate.perHour(time.Now())
		}
	}
	if j := &l.checkJob; j.client != nil {
		s.CheckOn = true
		s.CheckDone, s.CheckTodo, s.CheckFail = j.done.Load(), j.todo.Load(), j.fail.Load()
		s.CheckError, _ = j.err.Load().(string)
		s.CheckPaused = j.paused.Load()
		s.CheckRate = j.rate.perHour(time.Now())
	}
	if j := &l.xmpJob; j.on {
		s.XMPOn = true
		s.XMPDone, s.XMPTodo, s.XMPFail = j.done.Load(), j.todo.Load(), j.fail.Load()
		s.XMPError, _ = j.err.Load().(string)
		s.XMPRate = j.rate.perHour(time.Now())
	}
	return s
}

func itemID(root, rel string) string {
	h := sha1.Sum([]byte(root + "\x00" + rel))
	return hex.EncodeToString(h[:6])
}

func itemKey(root, rel string, size, mtime int64) string {
	h := sha1.Sum(fmt.Appendf(nil, "%s\x00%s\x00%d\x00%d", root, rel, size, mtime))
	return hex.EncodeToString(h[:10])
}

// keyOf is the cache key of an item: its file version plus an admin rotation
// and crop.
func (l *Library) keyOf(it *Item) string {
	k := itemKey(l.opt.Roots[it.Root].Name, it.Rel, it.Size, it.MTime)
	if it.Rot != 0 {
		h := sha1.Sum(fmt.Appendf(nil, "%s\x00rot%d", k, it.Rot))
		k = hex.EncodeToString(h[:10])
	}
	if c := it.Crop; c.On() {
		h := sha1.Sum(fmt.Appendf(nil, "%s\x00crop%.4f,%.4f,%.4f,%.4f", k, c.X, c.Y, c.W, c.H))
		k = hex.EncodeToString(h[:10])
	}
	return k
}

func (l *Library) loadIndex() {
	f, err := os.Open(filepath.Join(l.opt.CacheDir, "index.gob.gz"))
	if err != nil {
		return
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return
	}
	var idx indexFile
	if err := gob.NewDecoder(zr).Decode(&idx); err != nil || idx.Version != indexVersion {
		l.logf("index cache ignored (%v)", err)
		return
	}
	// Map cached items onto the configured roots by name
	byName := map[string]int{}
	for i, r := range l.opt.Roots {
		byName[r.Name] = i
	}
	var items []*Item
	moved := 0
	for _, it := range idx.Items {
		i, ok := byName[it.RootName]
		if !ok {
			continue
		}
		it.Root = i
		if !idx.VideoSidecars && it.Kind == Video && it.MetaSig != "" {
			it.MetaSig = "" // written into the file before; a sidecar now
			moved++
		}
		items = append(items, it)
	}
	if moved > 0 {
		l.logf("index: metadata of %d videos goes into sidecars now", moved)
		l.markDirty()
	}
	if n := l.addedFromImports(items); n > 0 {
		l.logf("index: import date or mark of %d files taken from the import folder's records", n)
		l.markDirty()
	}
	// Gob omits the private date fallback and folder-place flags. Rebuild
	// them from cached metadata before serving reviews, even with the NAS
	// offline. Import records above can add the Imported flag on restart.
	for _, it := range items {
		// edits.json can also be newer than the batched index save.
		if !it.Imported && !ApproxDate(it.TakenSrc) && l.override(it) == nil {
			continue
		}
		old := shownOrient(it)
		l.finishItem(it)
		if d := (orientMR[shownOrient(it)][1] - orientMR[old][1] + 360) % 360; d != 0 {
			turnFaces(it, d)
		}
	}
	l.setItems(items)
	l.formatsKnown.Store(idx.Formats)
	l.logf("index cache: %d items", len(items))
}

func (l *Library) setItems(items []*Item) { l.setItemsAs(items, false) }

// setItemsAs sets the list; scan: it is a scan's, which takes over what
// changed meanwhile (scandiff.go).
func (l *Library) setItemsAs(items []*Item, scan bool) {
	for _, it := range items {
		it.key = l.keyOf(it)
	}
	sortItems(items)
	m := make(map[string]*Item, len(items))
	for _, it := range items {
		m[it.ID] = it
	}
	l.mu.Lock()
	if d := l.scanDiff; d != nil {
		if scan {
			var changed bool
			if items, changed = d.apply(items, m); changed {
				pairLive(items) // a photo restored meanwhile and its video found by the scan
			}
			l.scanDiff = nil
		} else {
			d.record(l.byID, items, m)
		}
	}
	var photos, videos int
	for _, it := range items {
		if it.Kind != Video {
			photos++
		} else if it.LivePhoto == "" {
			videos++
		}
	}
	// faces put aside automatically (found twice) that go now (the photo is
	// gone, replaced, in the trash): their no face goes with them, under the
	// same lock as grouping puts faces aside, so a photo coming at that place
	// later does not find it
	var twins, back []string
	for _, o := range l.items {
		n := m[o.ID]
		for i, f := range o.Faces {
			if f.Twin && (n == nil || i >= len(n.Faces) || !n.Faces[i].Twin) {
				twins = append(twins, FaceRef{o.ID, i}.key())
			}
		}
	}
	// and the other way: a photo coming back (from the trash) with faces put
	// aside so gets their no face back
	for _, n := range items {
		if o := l.byID[n.ID]; o != nil {
			continue
		}
		for i, f := range n.Faces {
			if f.Twin {
				back = append(back, FaceRef{n.ID, i}.key())
			}
		}
	}
	dropped := len(twins) > 0 && l.people.clearNoFaceKeys(twins)
	if len(back) > 0 && l.people.setNoFaceKeys(back) {
		dropped = true
	}
	l.items, l.byID = items, m
	l.photos, l.videos = photos, videos
	l.mu.Unlock()
	if dropped {
		l.people.save()
	}
	l.bump()
}

func (l *Library) saveIndex() { l.saveIndexErr() }

// saveIndexErr is saveIndex, telling whether it worked.
func (l *Library) saveIndexErr() (err error) {
	l.saveMu.Lock()
	defer l.saveMu.Unlock()
	l.cancelSave() // this save takes what a pending one would save
	l.dirty.Store(false)
	start := time.Now()
	l.lastSave.Store(start.UnixNano()) // a markDirty meanwhile counts from here
	failed := func(e error) {
		err = e
		l.logf("save index: %v", e)
		l.dirty.Store(true) // try again later
		l.scheduleSave(saveGap)
	}
	// Snapshot mutable records under the library lock. Face embedding vectors
	// are immutable once assigned and can be shared with the writer.
	l.mu.RLock()
	items := make([]Item, len(l.items))
	idx := indexFile{Version: indexVersion, Items: make([]*Item, len(items)), Formats: l.formatsKnown.Load(), VideoSidecars: true}
	for i, it := range l.items {
		items[i] = *it
		items[i].Keywords = slices.Clone(it.Keywords)
		items[i].MetaFaces = slices.Clone(it.MetaFaces)
		items[i].Faces = slices.Clone(it.Faces)
		items[i].Extra = slices.Clone(it.Extra)
		idx.Items[i] = &items[i]
	}
	l.mu.RUnlock()
	locked := time.Since(start)
	diskMu.Lock()
	defer diskMu.Unlock()
	path := filepath.Join(l.opt.CacheDir, "index.gob.gz")
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		failed(err)
		return err
	}
	// the fastest compression: on a small machine the default took 2.4x as
	// long for an index a seventh smaller (most of it is face embeddings,
	// which hardly compress)
	zw, _ := gzip.NewWriterLevel(f, gzip.BestSpeed)
	err = gob.NewEncoder(zw).Encode(idx)
	if err == nil {
		err = zw.Close()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
		failed(err)
	}
	if d := time.Since(start); d > 5*time.Second {
		l.logf("save index: %v (%v of it holding the library lock)", d.Round(100*time.Millisecond), locked.Round(100*time.Millisecond))
	}
	return err
}

// saveDelay is the wait before a save, so that changes coming together
// are saved together; saveGap the least time between two saves for what was
// done on the page (at most some five minutes of it are lost when the
// program is killed); saveEvery the least time between two saves for work
// that is made again after a crash (face scans, metadata). The index is
// tens of megabytes: on an SD card each save keeps the disk busy for half a
// minute, slowing everything else that needs it.
var (
	saveDelay = pageDelay
	saveGap   = 4 * time.Minute
	saveEvery = resultsEvery
)

// markDirty schedules an index save: saveDelay from now, or saveEvery after
// the last save when that is later.
func (l *Library) markDirty() {
	l.dirty.Store(true)
	l.scheduleSave(l.saveWait(saveEvery))
}

// saveSoon is markDirty for what somebody did by hand: saved after
// saveDelay, or saveGap after the last save when that is later.
func (l *Library) saveSoon() {
	l.dirty.Store(true)
	l.scheduleSave(l.saveWait(saveGap))
}

func (l *Library) saveWait(gap time.Duration) time.Duration {
	wait := saveDelay
	if last := l.lastSave.Load(); last != 0 {
		wait = max(wait, time.Until(time.Unix(0, last).Add(gap)))
	}
	return wait
}

// cancelSave drops the pending save (a save runs now).
func (l *Library) cancelSave() {
	l.saveTimerMu.Lock()
	defer l.saveTimerMu.Unlock()
	if l.saveTimer != nil {
		l.saveTimer.Stop()
		l.saveTimer = nil
	}
	l.saveGen++ // a timer that fired already finds nothing to do
}

// scheduleSave makes sure a save comes within d: one pending save at a
// time, brought forward when needed.
func (l *Library) scheduleSave(d time.Duration) {
	if l.closing.Load() {
		return // Close saves last; no save after it (the cache may be another library's then)
	}
	l.saveTimerMu.Lock()
	defer l.saveTimerMu.Unlock()
	at := time.Now().Add(d)
	if l.saveTimer != nil {
		if !l.saveAt.After(at) {
			return // one comes soon enough
		}
		l.saveTimer.Stop()
	}
	l.saveGen++
	gen := l.saveGen
	l.saveAt = at
	l.saveTimer = background.AfterFunc(d, func() {
		l.saveTimerMu.Lock()
		current := l.saveGen == gen
		if current {
			l.saveTimer = nil
		}
		l.saveTimerMu.Unlock()
		if current && l.dirty.Load() && !l.closing.Load() { // not replaced or cancelled meanwhile
			// A save can occupy the SD card for seconds. Allow a short
			// grace period, bounded so a long session still checkpoints.
			if l.bgCtx != nil {
				ctx, cancel := context.WithTimeout(l.bgCtx, time.Minute)
				background.Wait(ctx)
				cancel()
			}
			l.saveTimerMu.Lock()
			current = l.saveGen == gen
			l.saveTimerMu.Unlock()
			if current && l.dirty.Load() && !l.closing.Load() {
				l.saveIndex()
			}
		}
	})
}

// --- favorites ---------------------------------------------------------------

// Favorites belong to an account. favorites.json maps user names to item keys
// (root name + "/" + rel). The file of older versions held one list for
// everybody; it is kept under the empty user name until an admin claims it.

func (l *Library) favKey(it *Item) string { return l.opt.Roots[it.Root].Name + "/" + it.Rel }

type favFile struct {
	Version int                 `json:"version"`
	Users   map[string][]string `json:"users"`
}

func (l *Library) loadFavs() {
	b, err := os.ReadFile(filepath.Join(l.opt.CacheDir, "favorites.json"))
	if err != nil {
		return
	}
	var legacy []string
	if json.Unmarshal(b, &legacy) == nil {
		set := map[string]bool{}
		for _, k := range legacy {
			set[k] = true
		}
		l.favs[""] = set
		return
	}
	var f favFile
	if json.Unmarshal(b, &f) == nil {
		for u, keys := range f.Users {
			set := map[string]bool{}
			for _, k := range keys {
				set[k] = true
			}
			l.favs[u] = set
		}
	}
}

// saveFavs writes favorites.json; the caller holds favMu.
func (l *Library) saveFavs() error {
	f := favFile{Version: 2, Users: map[string][]string{}}
	for u, set := range l.favs {
		if len(set) == 0 {
			continue
		}
		keys := make([]string, 0, len(set))
		for k := range set {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		f.Users[u] = keys
	}
	b, _ := json.MarshalIndent(f, "", " ")
	return writeFileAtomic(filepath.Join(l.opt.CacheDir, "favorites.json"), b)
}

// IsFav reports whether an item is one of user's favorites. Without an
// account ("") nothing is a favorite.
func (l *Library) IsFav(user string, it *Item) bool {
	if user == "" {
		return false
	}
	l.favMu.Lock()
	defer l.favMu.Unlock()
	return l.favs[user][l.favKey(it)]
}

// FavCount returns how many favorites user has.
func (l *Library) FavCount(user string) int {
	l.favMu.Lock()
	defer l.favMu.Unlock()
	return len(l.favs[user])
}

// SetFav marks or unmarks favorites of user.
func (l *Library) SetFav(user string, ids []string, on bool) error {
	if user == "" {
		return errors.New("favorites need an account")
	}
	l.favMu.Lock()
	defer l.favMu.Unlock()
	set := l.favs[user]
	if set == nil {
		set = map[string]bool{}
		l.favs[user] = set
	}
	for _, id := range ids {
		if it := l.Get(id); it != nil {
			if on {
				set[l.favKey(it)] = true
			} else {
				delete(set, l.favKey(it))
			}
		}
	}
	l.bump()
	return l.saveFavs()
}

// ClaimLegacyFavs gives the favorites of older versions (one list for
// everybody) to user, typically the first admin.
func (l *Library) ClaimLegacyFavs(user string) error {
	if user == "" {
		return nil
	}
	l.favMu.Lock()
	defer l.favMu.Unlock()
	legacy := l.favs[""]
	if len(legacy) == 0 {
		return nil
	}
	set := l.favs[user]
	if set == nil {
		set = map[string]bool{}
		l.favs[user] = set
	}
	for k := range legacy {
		set[k] = true
	}
	delete(l.favs, "")
	l.bump()
	return l.saveFavs()
}

// DropUserFavs forgets the favorites and marks for deletion of a deleted
// account. Its notes stay: other people may have read them.
func (l *Library) DropUserFavs(user string) error {
	l.favMu.Lock()
	defer l.favMu.Unlock()
	_, f := l.favs[user]
	_, m := l.marks.users[user]
	if !f && !m {
		return nil
	}
	delete(l.favs, user)
	delete(l.marks.users, user)
	l.bump()
	if m {
		if err := l.saveMarks(); err != nil {
			return err
		}
	}
	return l.saveFavs()
}

// RenameKeys moves per-file state (favorites of every user) from old item
// keys (root name + "/" + rel) to new ones after files were moved.
func (l *Library) RenameKeys(pairs map[string]string) error {
	if len(pairs) == 0 {
		return nil
	}
	l.renameAI(pairs)
	l.renameOCR(pairs)
	l.renameSpeech(pairs)
	l.renameDupes(pairs)
	l.renameNotes(pairs)
	l.renameCleanup(pairs)
	l.favMu.Lock()
	defer l.favMu.Unlock()
	if l.renameMarks(pairs) {
		if err := l.saveMarks(); err != nil {
			l.logf("marks.json: %v", err)
		}
		l.bump()
	}
	changed := false
	for _, set := range l.favs {
		for from, to := range pairs {
			if set[from] {
				delete(set, from)
				if to != "" {
					set[to] = true
				}
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	l.bump()
	return l.saveFavs()
}

func writeFileAtomic(path string, b []byte) error {
	// Keep interactive saves ordered without making an answer wait for
	// the entire multi-megabyte index to compress and reach the SD card.
	mu := &diskMu
	switch filepath.Base(path) {
	case virtualFile, "events.json", "edits.json", "favorites.json", "notes.json", "trash.json":
		mu = &interactiveDiskMu
	}
	mu.Lock()
	defer mu.Unlock()
	// a temp file of its own: two saves at once must not rename each
	// other's away ("rename dupes.json.tmp: no such file or directory");
	// it is made 0600, only for the gallery's own user
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// --- media type helpers -----------------------------------------------------

var photoExt = map[string]bool{
	".jpg": true, ".jpeg": true, ".jpe": true, ".png": true, ".gif": true, ".webp": true,
	".heic": true, ".heif": true, ".avif": true, ".bmp": true, ".tif": true, ".tiff": true,
	".arw": true, ".cr2": true, ".cr3": true, ".nef": true, ".dng": true, ".orf": true, ".rw2": true, ".raf": true,
}

var videoExt = map[string]bool{
	".mov": true, ".mp4": true, ".m4v": true, ".3gp": true, ".avi": true, ".mts": true, ".m2ts": true,
	".mkv": true, ".webm": true, ".mpg": true, ".mpeg": true, ".wmv": true, ".flv": true,
}

var rawExt = map[string]bool{".arw": true, ".cr2": true, ".cr3": true, ".nef": true, ".dng": true, ".orf": true, ".rw2": true, ".raf": true}

// KindOf tells photos from videos by the file extension (0: neither).
func KindOf(name string) Kind {
	ext := strings.ToLower(filepath.Ext(name))
	switch {
	case photoExt[ext]:
		return Photo
	case videoExt[ext]:
		return Video
	}
	return 0
}
