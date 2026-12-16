package cli

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/oomerevren-beep/agent-rewind/internal/session"
)

// Bundle format (tar.gz), shareable as a single file (e.g. attached to a PR):
//
//	rewind-session.json          envelope: run metadata + exported step
//	runs/<runID>/run.json        full run record
//	runs/<runID>/steps/NNNN.json every step manifest of that run
//	runs/<runID>/output.log      captured terminal output (if any)
//	blobs/<hh>/<sha256>          union of blobs referenced by those manifests

type bundleMeta struct {
	Format     string       `json:"format"`
	ExportedAt time.Time    `json:"exported_at"`
	Run        session.Run  `json:"run"`
	Step       session.Step `json:"step"`
}

const bundleFormat = "rewind-session/1"

func (e env) cmdExport(args []string, stdout io.Writer) error {
	f := parseFlags(args)
	if len(f.rest) == 0 {
		return fmt.Errorf("usage: rewind export <step> [--out file.rewind.tar.gz]")
	}
	runs, err := e.loadRuns()
	if err != nil {
		return err
	}
	run, step, err := session.ResolveStep(runs, f.rest[0])
	if err != nil {
		return err
	}
	out := f.out
	if out == "" {
		out = fmt.Sprintf("rewind-%s.tar.gz", session.DisplayID(runs, step))
	}
	if !filepath.IsAbs(out) {
		out = filepath.Join(e.root, out)
	}
	meta := bundleMeta{Format: bundleFormat, ExportedAt: time.Now(), Run: run, Step: step}
	meta.Run.Steps = nil

	// union of referenced blobs
	hashSet := map[string]bool{}
	for _, s := range run.Steps {
		for _, en := range s.Manifest.Files {
			hashSet[en.Hash] = true
		}
	}
	hashes := make([]string, 0, len(hashSet))
	for h := range hashSet {
		hashes = append(hashes, h)
	}
	sort.Strings(hashes)

	fh, err := os.Create(out)
	if err != nil {
		return err
	}
	defer fh.Close()
	gw := gzip.NewWriter(fh)
	tw := tar.NewWriter(gw)
	addBytes := func(name string, data []byte) error {
		hdr := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(data)), ModTime: time.Now()}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err := tw.Write(data)
		return err
	}
	metaJSON, _ := json.MarshalIndent(meta, "", "  ")
	if err := addBytes("rewind-session.json", metaJSON); err != nil {
		return err
	}
	runJSON, _ := json.MarshalIndent(meta.Run, "", "  ")
	if err := addBytes(path.Join("runs", run.ID, "run.json"), runJSON); err != nil {
		return err
	}
	for _, s := range run.Steps {
		b, _ := json.MarshalIndent(s, "", "  ")
		if err := addBytes(path.Join("runs", run.ID, "steps", fmt.Sprintf("%04d.json", s.Index)), b); err != nil {
			return err
		}
	}
	if b, err := os.ReadFile(session.LogPath(e.rwDir, run.ID)); err == nil {
		_ = addBytes(path.Join("runs", run.ID, "output.log"), b)
	}
	for _, h := range hashes {
		data, err := e.st.Get(h)
		if err != nil {
			return fmt.Errorf("export: %w", err)
		}
		if err := addBytes(path.Join("blobs", h[:2], h), data); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gw.Close(); err != nil {
		return err
	}
	info, _ := os.Stat(out)
	fmt.Fprintf(stdout, "exported step %s (run %s, %d steps, %d blobs) -> %s (%d bytes)\n",
		session.DisplayID(runs, step), run.ID, len(run.Steps), len(hashes), out, info.Size())
	return nil
}

func (e env) cmdImport(args []string, stdout io.Writer) error {
	f := parseFlags(args)
	if len(f.rest) == 0 {
		return fmt.Errorf("usage: rewind import <file.rewind.tar.gz>")
	}
	p := f.rest[0]
	if !filepath.IsAbs(p) {
		p = filepath.Join(e.root, p)
	}
	fh, err := os.Open(p)
	if err != nil {
		return err
	}
	defer fh.Close()
	gr, err := gzip.NewReader(fh)
	if err != nil {
		return fmt.Errorf("not a gzip file: %w", err)
	}
	tr := tar.NewReader(gr)

	importDir := filepath.Join(e.rwDir, "imports", time.Now().Format("20060102-150405"))
	blobCount := 0
	var meta bundleMeta
	haveMeta := false
	var runFiles []string // relative paths installed under imports/<ts>/

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := path.Clean(hdr.Name)
		// Reject traversal/absolute/unknown entries outright.
		if strings.HasPrefix(name, "..") || path.IsAbs(name) || strings.Contains(name, ":") {
			return fmt.Errorf("unsafe bundle entry %q", hdr.Name)
		}
		allowed := name == "rewind-session.json" || strings.HasPrefix(name, "runs/") || strings.HasPrefix(name, "blobs/")
		if !allowed {
			return fmt.Errorf("unexpected bundle entry %q", hdr.Name)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		if strings.HasPrefix(name, "blobs/") {
			base := path.Base(name)
			sum := sha256.Sum256(data)
			if hex.EncodeToString(sum[:]) != base {
				return fmt.Errorf("blob %s does not match its content hash", base)
			}
			if _, err := e.st.Put(data); err != nil {
				return err
			}
			blobCount++
			continue
		}
		if name == "rewind-session.json" {
			if err := json.Unmarshal(data, &meta); err != nil {
				return fmt.Errorf("bad bundle envelope: %w", err)
			}
			if meta.Format != bundleFormat {
				return fmt.Errorf("unsupported bundle format %q", meta.Format)
			}
			haveMeta = true
		}
		// runs/ entries (and envelope copy) land under imports/<ts>/
		dest := filepath.Join(importDir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dest, data, 0o644); err != nil {
			return err
		}
		runFiles = append(runFiles, name)
	}
	if !haveMeta {
		return fmt.Errorf("bundle has no rewind-session.json envelope")
	}
	// Install the run into .rewind/runs/ when its id is new, so it shows in
	// `rewind list` and can be rewound to immediately.
	runID := meta.Run.ID
	dstRun := filepath.Join(e.rwDir, "runs", runID)
	installed := false
	if _, err := os.Stat(dstRun); os.IsNotExist(err) {
		srcRun := filepath.Join(importDir, "runs", runID)
		if _, err := os.Stat(srcRun); err == nil {
			if err := copyDir(srcRun, dstRun); err != nil {
				return err
			}
			installed = true
		}
	}
	fmt.Fprintf(stdout, "imported bundle: run %s, exported step %s (index %d), %d blobs verified\n",
		runID, meta.Step.ID(), meta.Step.Index, blobCount)
	if installed {
		fmt.Fprintf(stdout, "run installed — see it with `rewind list`, jump with `rewind %s --yes`\n", meta.Step.ID())
	} else {
		fmt.Fprintf(stdout, "run already present locally; extracted copy kept at %s\n", importDir)
	}
	return nil
}

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, info.Mode())
	})
}
