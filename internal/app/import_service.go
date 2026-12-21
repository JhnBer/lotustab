package app

import (
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"lotustab/internal/core/driver"
)

const (
	importProgressEvent = "import:progress"
	importProgressEvery = 150 * time.Millisecond
)

// ImportFile is the script chosen for an import.
type ImportFile struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Canceled bool   `json:"canceled"`
}

// ImportRequest runs one SQL script against a connected profile.
type ImportRequest struct {
	ProfileID       string `json:"profileId"`
	Database        string `json:"database"`
	Path            string `json:"path"`
	ContinueOnError bool   `json:"continueOnError"`
	// ReplaceTables drops existing tables the script creates again.
	ReplaceTables bool `json:"replaceTables"`
}

// ImportResult is returned when an import finishes, stops or is canceled.
type ImportResult struct {
	Statements int64                `json:"statements"`
	Failed     int64                `json:"failed"`
	Errors     []driver.ImportError `json:"errors"`
	Stopped    bool                 `json:"stopped"`
	Canceled   bool                 `json:"canceled"`
	Bytes      int64                `json:"bytes"`
	DurationMs int64                `json:"durationMs"`
}

// ImportProgress is emitted on import:progress while a script runs. Bytes
// counts bytes read from the file (compressed bytes for .gz) out of TotalBytes.
type ImportProgress struct {
	Statements int64  `json:"statements"`
	Failed     int64  `json:"failed"`
	Bytes      int64  `json:"bytes"`
	TotalBytes int64  `json:"totalBytes"`
	Statement  string `json:"statement,omitempty"`
}

// ImportService runs SQL scripts against connected databases.
type ImportService struct {
	connections *ConnectionsService
	mu          sync.Mutex
	busy        bool
}

// NewImportService constructs the Wails import service.
func NewImportService(connections *ConnectionsService) *ImportService {
	return &ImportService{connections: connections}
}

// ChooseFile opens a native dialog to pick a SQL script.
func (s *ImportService) ChooseFile() (*ImportFile, error) {
	appl := application.Get()
	if appl == nil {
		return nil, fmt.Errorf("application is not running")
	}
	chosen, err := appl.Dialog.OpenFile().
		CanChooseFiles(true).
		CanChooseDirectories(false).
		SetTitle("Choose SQL file to import").
		AddFilter("SQL (.sql, .sql.gz)", "*.sql;*.gz").
		PromptForSingleSelection()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(chosen) == "" {
		return &ImportFile{Canceled: true}, nil
	}
	return describeImportFile(chosen)
}

// CanImport reports whether the profile is connected and its driver imports SQL.
func (s *ImportService) CanImport(profileID string) bool {
	return s.importable(profileID)
}

// HasImportableConnection reports whether any connected profile can import.
func (s *ImportService) HasImportableConnection() bool {
	for _, id := range s.connections.manager.IDs() {
		if s.importable(id) {
			return true
		}
	}
	return false
}

func (s *ImportService) importable(profileID string) bool {
	if _, ok := s.connections.manager.Get(profileID); !ok {
		return false
	}
	profile, err := s.connections.store.Get(profileID)
	if err != nil {
		return false
	}
	d, err := s.connections.registry.Get(profile.DriverID)
	if err != nil {
		return false
	}
	for _, f := range driver.ImportFormatsOf(d) {
		if f == driver.ImportFormatSQL {
			return true
		}
	}
	return false
}

// ImportSQL runs a .sql or gzip-compressed .sql file on a connected profile.
func (s *ImportService) ImportSQL(ctx context.Context, req ImportRequest) (*ImportResult, error) {
	req.ProfileID = strings.TrimSpace(req.ProfileID)
	req.Path = strings.TrimSpace(req.Path)
	if req.ProfileID == "" {
		return nil, fmt.Errorf("profile is required")
	}
	if req.Path == "" {
		return nil, fmt.Errorf("file is required")
	}
	if _, ok := s.connections.manager.Get(req.ProfileID); !ok {
		return nil, fmt.Errorf("connect to the database before importing")
	}
	if !s.importable(req.ProfileID) {
		return nil, fmt.Errorf("this connection does not support SQL import")
	}
	if !s.begin() {
		return nil, fmt.Errorf("an import is already running")
	}
	defer s.end()

	f, err := os.Open(req.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	counter := &countingReader{r: f}
	script, closeScript, err := openScript(counter)
	if err != nil {
		return nil, err
	}
	defer closeScript()

	started := time.Now()
	total := info.Size()
	var lastEmit time.Time
	emit := func(p driver.ImportProgress, force bool) {
		if !force && time.Since(lastEmit) < importProgressEvery {
			return
		}
		lastEmit = time.Now()
		emitImportProgress(ImportProgress{
			Statements: p.Statements,
			Failed:     p.Failed,
			Bytes:      counter.n.Load(),
			TotalBytes: total,
			Statement:  driver.PreviewStatement(p.Statement),
		})
	}
	emit(driver.ImportProgress{}, true)
	log.Printf("import: %s into profile %s database %q", filepath.Base(req.Path), req.ProfileID, req.Database)

	res, err := func() (*driver.ImportResult, error) {
		ctx, done := s.connections.Track(ctx, req.ProfileID)
		defer done()
		conn, err := s.connections.ensureOpen(ctx, req.ProfileID)
		if err != nil {
			return nil, err
		}
		importer, ok := conn.(driver.ScriptImporter)
		if !ok {
			return nil, fmt.Errorf("this connection does not support SQL import")
		}
		return importer.ImportScript(ctx, driver.ImportScriptRequest{
			Script:          script,
			Database:        strings.TrimSpace(req.Database),
			ContinueOnError: req.ContinueOnError,
			ReplaceTables:   req.ReplaceTables,
		}, func(p driver.ImportProgress) { emit(p, false) })
	}()

	out := &ImportResult{
		Errors:     []driver.ImportError{},
		Bytes:      counter.n.Load(),
		DurationMs: time.Since(started).Milliseconds(),
	}
	if res != nil {
		out.Statements = res.Statements
		out.Failed = res.Failed
		out.Stopped = res.Stopped
		if res.Errors != nil {
			out.Errors = res.Errors
		}
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
			out.Canceled = true
			return out, nil
		}
		return nil, err
	}
	return out, nil
}

// openScript returns the decompressed script; gzip is detected by its magic bytes.
func openScript(r io.Reader) (io.Reader, func(), error) {
	br := bufio.NewReaderSize(r, 64<<10)
	magic, _ := br.Peek(2)
	if len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		zr, err := gzip.NewReader(br)
		if err != nil {
			return nil, nil, fmt.Errorf("read gzip: %w", err)
		}
		return zr, func() { _ = zr.Close() }, nil
	}
	return br, func() {}, nil
}

func describeImportFile(path string) (*ImportFile, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%s is a folder", path)
	}
	return &ImportFile{Path: path, Name: filepath.Base(path), Size: info.Size()}, nil
}

type countingReader struct {
	r io.Reader
	n atomic.Int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n.Add(int64(n))
	return n, err
}

func (s *ImportService) begin() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy {
		return false
	}
	s.busy = true
	return true
}

func (s *ImportService) end() {
	s.mu.Lock()
	s.busy = false
	s.mu.Unlock()
}

func emitImportProgress(p ImportProgress) {
	if appl := application.Get(); appl != nil {
		appl.Event.Emit(importProgressEvent, p)
	}
}
