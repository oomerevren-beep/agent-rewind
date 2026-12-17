package cli

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/oomerevren-beep/agent-rewind/internal/session"
	"github.com/oomerevren-beep/agent-rewind/internal/snapshot"
	"github.com/oomerevren-beep/agent-rewind/internal/store"
)

// Bundle format (tar.gz), shareable as a single file (e.g. attached to a PR):
//
//	rewind-session.json          envelope: run metadata + exported step
//	runs/<runID>/run.json        full run record
//	runs/<runID>/steps/NNNN.json selected step manifests
//	runs/<runID>/output.log      captured terminal output (unless --no-log)
//	blobs/<hh>/<sha256>          union of blobs referenced by those manifests
//
// A bundle therefore contains the run's commands and terminal output too —
// review it before sharing (export warns when sensitive-looking paths are
// included). Import treats bundles as untrusted: size/count limits apply,
// everything is staged and fully validated before anything is committed
// to the store or installed as a run.

type bundleMeta struct {
	Format     string       `json:"format"`
	ExportedAt time.Time    `json:"exported_at"`
	Run        session.Run  `json:"run"`
	Step       session.Step `json:"step"`
}

const bundleFormat = "rewind-session/1"

// Import resource limits. Vars (not consts) so tests can shrink them.
var (
	maxBundleCompressedBytes int64 = 256 << 20 // compressed archive size
	maxBundleEntryBytes      int64 = 512 << 20 // per tar entry, uncompressed
	maxBundleTotalBytes      int64 = 1 << 30   // total uncompressed (gzip-bomb guard)
	maxBundleEntries         int   = 20000
	maxEnvelopeBytes         int64 = 1 << 20
)

var validRunIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func validRunID(id string) bool {
	return validRunIDRe.MatchString(id) && !strings.Contains(id, "..")
}

func sanitizeExportSteps(steps []session.Step, patterns []string) []session.Step {
	if len(patterns) == 0 {
		return steps
	}
	excluded := func(p string) bool {
		for _, pattern := range patterns {
			if snapshot.IsIgnoredPath(p, []string{pattern}) {
				return true
			}
		}
		return false
	}
	out := make([]session.Step, 0, len(steps))
	filterPaths := func(paths []string) []string {
		filtered := make([]string, 0, len(paths))
		for _, p := range paths {
			if !excluded(p) {
				filtered = append(filtered, p)
			}
		}
		return filtered
	}
	for _, original := range steps {
		s := original
		s.Manifest.Preserve = append([]string(nil), original.Manifest.Preserve...)
		for _, pattern := range patterns {
			found := false
			for _, existing := range s.Manifest.Preserve {
				if existing == pattern {
					found = true
					break
				}
			}
			if !found {
				s.Manifest.Preserve = append(s.Manifest.Preserve, pattern)
			}
		}
		s.Manifest.Files = make(map[string]snapshot.Entry, len(original.Manifest.Files))
		for p, en := range original.Manifest.Files {
			if !excluded(p) {
				s.Manifest.Files[p] = en
			}
		}
		s.Added = filterPaths(original.Added)
		s.Modified = filterPaths(original.Modified)
		s.Deleted = filterPaths(original.Deleted)
		out = append(out, s)
	}
	return out
}

func (e env) cmdExport(args []string, stdout io.Writer) error {
	// Reject malformed flag use up front: silently dropping a trailing
	// --exclude, treating a blank --from as absent, or ignoring an extra
	// operand would widen the export beyond what the user asked for.
	for i, a := range args {
		switch {
		case a == "--exclude":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
				return fmt.Errorf("--exclude requires a value")
			}
		case a == "--from":
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" || strings.HasPrefix(args[i+1], "--") {
				return fmt.Errorf("--from requires a step value")
			}
		case strings.HasPrefix(a, "--from="):
			if strings.TrimSpace(strings.TrimPrefix(a, "--from=")) == "" {
				return fmt.Errorf("--from requires a step value")
			}
		}
	}
	f := parseFlags(args)
	if len(f.rest) == 0 {
		return fmt.Errorf("usage: agent-rewind export <step> [--from <step>] [--step-only] [--no-log] [--redact-command] [--redact-name] [--exclude pattern] [--out file.rewind.tar.gz]")
	}
	if len(f.rest) > 1 {
		return fmt.Errorf("export: unexpected extra operand %q (usage: agent-rewind export <step> [--from <step>] [--step-only] [--no-log] [--redact-command] [--redact-name] [--exclude pattern] [--out file.rewind.tar.gz])", f.rest[1])
	}
	runs, err := e.loadRuns()
	if err != nil {
		return err
	}
	run, step, err := session.ResolveStep(runs, f.rest[0])
	if err != nil {
		return err
	}
	selectedSteps := run.Steps
	if f.stepOnly && f.from != "" {
		return fmt.Errorf("--step-only and --from cannot be used together")
	}
	for _, pattern := range f.exclude {
		pattern = strings.TrimPrefix(filepath.ToSlash(pattern), "./")
		if pattern == "" || strings.HasPrefix(pattern, "!") {
			return fmt.Errorf("--exclude requires a non-empty ignore pattern; negated patterns are not supported")
		}
	}
	for i := range f.exclude {
		f.exclude[i] = strings.TrimPrefix(filepath.ToSlash(f.exclude[i]), "./")
	}
	if err := snapshot.ValidatePreservePatterns(f.exclude); err != nil {
		return fmt.Errorf("invalid --exclude pattern: %w", err)
	}
	if f.stepOnly {
		selectedSteps = []session.Step{step}
	} else if f.from != "" {
		fromRun, fromStep, err := session.ResolveStep(runs, f.from)
		if err != nil {
			return fmt.Errorf("resolving --from step: %w", err)
		}
		if fromRun.ID != run.ID {
			return fmt.Errorf("--from and export target must belong to the same run")
		}
		if fromStep.Index > step.Index {
			return fmt.Errorf("--from step must not come after the export target")
		}
		selectedSteps = nil
		for _, candidate := range run.Steps {
			if candidate.Index >= fromStep.Index && candidate.Index <= step.Index {
				selectedSteps = append(selectedSteps, candidate)
			}
		}
	}
	selectedSteps = sanitizeExportSteps(selectedSteps, f.exclude)
	for _, selected := range selectedSteps {
		if selected.Index == step.Index && selected.RunID == step.RunID {
			step = selected
			break
		}
	}
	exportRun := run
	if f.redactCommand {
		exportRun.Command = []string{"[redacted]"}
	}
	if f.redactName {
		exportRun.Name = "[redacted]"
	}
	// Warn (but allow) when the bundle would carry sensitive-looking files:
	// captures made before today's defaults, or imported sessions. The
	// bundle also embeds this run's terminal output, which may itself
	// contain secrets printed by the agent.
	sensitive := map[string]bool{}
	for _, s := range selectedSteps {
		for p := range s.Manifest.Files {
			if snapshot.IsSensitivePath(p) {
				sensitive[p] = true
			}
		}
	}
	if len(sensitive) > 0 {
		names := make([]string, 0, len(sensitive))
		for p := range sensitive {
			names = append(names, p)
		}
		sort.Strings(names)
		if f.noLog {
			fmt.Fprintf(stdout, "warning: this bundle will contain files that look sensitive (%s). Review before sharing.\n", strings.Join(names, ", "))
		} else {
			fmt.Fprintf(stdout, "warning: this bundle will contain files that look sensitive (%s) plus the captured terminal output, which may include secrets. Review before sharing.\n", strings.Join(names, ", "))
		}
	}
	// Content-based warnings. Matched secret material is never printed —
	// warnings name only paths / locations.
	{
		hashPaths := map[string][]string{}
		for _, s := range selectedSteps {
			for p, en := range s.Manifest.Files {
				hashPaths[en.Hash] = append(hashPaths[en.Hash], p)
			}
		}
		var hits []string
		for h, ps := range hashPaths {
			if data, err := e.st.Get(h); err == nil && looksLikeCredential(data) {
				hits = append(hits, ps...)
			}
		}
		if len(hits) > 0 {
			sort.Strings(hits)
			fmt.Fprintf(stdout, "warning: %d file(s) in this bundle look like credential material by content (%s). Review before sharing.\n", len(hits), strings.Join(hits, ", "))
		}
		if !f.noLog {
			if b, err := os.ReadFile(session.LogPath(e.rwDir, run.ID)); err == nil && looksLikeCredential(b) {
				fmt.Fprintln(stdout, "warning: the captured terminal output in this bundle looks like it may contain credential material. Review before sharing.")
			}
		}
		if !f.redactCommand && looksLikeCredential([]byte(strings.Join(run.Command, " "))) {
			fmt.Fprintln(stdout, "warning: this run's command line looks like it may contain credential material. Review before sharing.")
		}
		if !f.redactName && looksLikeCredential([]byte(run.Name)) {
			fmt.Fprintln(stdout, "warning: this run's name looks like it may contain credential material. Review before sharing.")
		}
	}

	out := f.out
	if out == "" {
		out = fmt.Sprintf("rewind-%s.tar.gz", session.DisplayID(runs, step))
	}
	if !filepath.IsAbs(out) {
		out = filepath.Join(e.root, out)
	}
	meta := bundleMeta{Format: bundleFormat, ExportedAt: time.Now(), Run: exportRun, Step: step}
	meta.Run.Steps = nil

	// union of referenced blobs
	hashSet := map[string]bool{}
	for _, s := range selectedSteps {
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
	for _, s := range selectedSteps {
		b, _ := json.MarshalIndent(s, "", "  ")
		if err := addBytes(path.Join("runs", run.ID, "steps", fmt.Sprintf("%04d.json", s.Index)), b); err != nil {
			return err
		}
	}
	if !f.noLog {
		if b, err := os.ReadFile(session.LogPath(e.rwDir, run.ID)); err == nil {
			_ = addBytes(path.Join("runs", run.ID, "output.log"), b)
		}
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
	options := make([]string, 0, 4)
	if f.noLog {
		options = append(options, "terminal log omitted")
	}
	if f.redactCommand {
		options = append(options, "command redacted")
	}
	if f.redactName {
		options = append(options, "run name redacted")
	}
	if len(f.exclude) > 0 {
		options = append(options, fmt.Sprintf("%d exclusion pattern(s)", len(f.exclude)))
	}
	optionSummary := ""
	if len(options) > 0 {
		optionSummary = "; " + strings.Join(options, ", ")
	}
	fmt.Fprintf(stdout, "exported step %s (run %s, %d steps, %d blobs%s) -> %s (%d bytes)\n",
		session.DisplayID(runs, step), run.ID, len(selectedSteps), len(hashes), optionSummary, out, info.Size())
	return nil
}

// copyLimited copies at most limit+1 bytes and reports overflow as an error,
// so an oversized entry is detected without unbounded memory use.
func copyLimited(dst io.Writer, src io.Reader, limit int64, what string) (int64, error) {
	n, err := io.Copy(dst, io.LimitReader(src, limit+1))
	if err != nil {
		return n, err
	}
	if n > limit {
		return n, fmt.Errorf("%s exceeds limit of %d bytes", what, limit)
	}
	return n, nil
}

func manifestsEqual(a, b snapshot.Manifest) bool {
	if len(a.Files) != len(b.Files) || !slices.Equal(a.Ignored, b.Ignored) || !slices.Equal(a.Preserve, b.Preserve) {
		return false
	}
	for p, ea := range a.Files {
		eb, ok := b.Files[p]
		if !ok || ea != eb {
			return false
		}
	}
	return true
}

func validateManifest(m snapshot.Manifest, where string, patterns []string) error {
	if err := snapshot.ValidateIgnorePatterns(m.Ignored); err != nil {
		return fmt.Errorf("%s: %w", where, err)
	}
	if err := snapshot.ValidatePreservePatterns(m.Preserve); err != nil {
		return fmt.Errorf("%s: %w", where, err)
	}
	if err := snapshot.ValidateManifestShape(m); err != nil {
		return fmt.Errorf("%s: %w", where, err)
	}
	for p, en := range m.Files {
		if err := snapshot.ValidatePath(p); err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
		if snapshot.IsIgnoredPath(p, patterns) {
			return fmt.Errorf("%s: path %q is ignored by the local .gitignore/.rewindignore", where, p)
		}
		if snapshot.IsIgnoredPath(p, append(m.Ignored, m.Preserve...)) {
			return fmt.Errorf("%s: path %q is both included and marked for preservation", where, p)
		}
		if !store.ValidHash(en.Hash) {
			return fmt.Errorf("%s: invalid blob hash for %q", where, p)
		}
	}
	return nil
}

// validateStepChangePaths checks the human-facing Added/Modified/Deleted
// path lists carried by a step record. They never drive a restore, but
// they are displayed by show/timeline and must not smuggle unsafe or
// control-character paths into an installed run.
func validateStepChangePaths(s session.Step, where string) error {
	for _, list := range [][]string{s.Added, s.Modified, s.Deleted} {
		for _, p := range list {
			if err := snapshot.ValidatePath(p); err != nil {
				return fmt.Errorf("%s: invalid changed path %q: %w", where, p, err)
			}
		}
	}
	return nil
}

func (e env) cmdImport(args []string, stdout io.Writer) error {
	f := parseFlags(args)
	if len(f.rest) == 0 {
		return fmt.Errorf("usage: agent-rewind import <file.rewind.tar.gz>")
	}
	p := f.rest[0]
	if !filepath.IsAbs(p) {
		p = filepath.Join(e.root, p)
	}
	info, err := os.Stat(p)
	if err != nil {
		return err
	}
	if info.Size() > maxBundleCompressedBytes {
		return fmt.Errorf("bundle too large: %d bytes (limit %d)", info.Size(), maxBundleCompressedBytes)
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
	defer gr.Close()

	lk, err := acquireLock(e.rwDir)
	if err != nil {
		return err
	}
	defer lk.Release()

	// Phase 1: stream into a staging area under .rewind/imports/, enforcing
	// limits. Nothing is written to the store or runs/ in this phase, so a
	// rejected bundle leaves no partial state behind (staging is removed).
	importsDir := filepath.Join(e.rwDir, "imports")
	if err := os.MkdirAll(importsDir, 0o755); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(importsDir, ".staging-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)

	tr := tar.NewReader(gr)
	var total int64
	entries := 0
	blobFiles := []string{} // staged paths, relative to staging
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		entries++
		if entries > maxBundleEntries {
			return fmt.Errorf("bundle has more than %d entries", maxBundleEntries)
		}
		name := path.Clean(hdr.Name)
		if strings.HasPrefix(name, "..") || path.IsAbs(name) || strings.Contains(name, ":") {
			return fmt.Errorf("unsafe bundle entry %q", hdr.Name)
		}
		allowed := name == "rewind-session.json" || strings.HasPrefix(name, "runs/") || strings.HasPrefix(name, "blobs/")
		if !allowed {
			return fmt.Errorf("unexpected bundle entry %q", hdr.Name)
		}
		limit := maxBundleEntryBytes
		if name == "rewind-session.json" {
			limit = maxEnvelopeBytes
		}
		dest := filepath.Join(staging, filepath.FromSlash(name))
		if !strings.HasPrefix(dest, staging+string(filepath.Separator)) {
			return fmt.Errorf("unsafe bundle entry %q", hdr.Name)
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		out, err := os.Create(dest)
		if err != nil {
			return err
		}
		n, cerr := copyLimited(out, tr, limit, "entry "+name)
		out.Close()
		if cerr != nil {
			return cerr
		}
		total += n
		if total > maxBundleTotalBytes {
			return fmt.Errorf("bundle uncompressed size exceeds limit of %d bytes", maxBundleTotalBytes)
		}
		if strings.HasPrefix(name, "blobs/") {
			blobFiles = append(blobFiles, dest)
		}
	}

	// Phase 2: validate the staged bundle completely before committing.
	envBytes, err := os.ReadFile(filepath.Join(staging, "rewind-session.json"))
	if err != nil {
		return fmt.Errorf("bundle has no rewind-session.json envelope")
	}
	var meta bundleMeta
	if err := json.Unmarshal(envBytes, &meta); err != nil {
		return fmt.Errorf("bad bundle envelope: %w", err)
	}
	if meta.Format != bundleFormat {
		return fmt.Errorf("unsupported bundle format %q", meta.Format)
	}
	if !validRunID(meta.Run.ID) {
		return fmt.Errorf("invalid run id %q in bundle", meta.Run.ID)
	}
	patterns := snapshot.LoadIgnorePatterns(e.root)
	if err := validateManifest(meta.Step.Manifest, "exported step", patterns); err != nil {
		return err
	}
	stagedRun := filepath.Join(staging, "runs", meta.Run.ID)
	runJSONBytes, err := os.ReadFile(filepath.Join(stagedRun, "run.json"))
	if err != nil {
		return fmt.Errorf("bundle is missing runs/%s/run.json", meta.Run.ID)
	}
	var stagedRunRec session.Run
	if err := json.Unmarshal(runJSONBytes, &stagedRunRec); err != nil {
		return fmt.Errorf("bad run.json: %w", err)
	}
	if stagedRunRec.ID != meta.Run.ID {
		return fmt.Errorf("run.json id %q does not match envelope run %q", stagedRunRec.ID, meta.Run.ID)
	}
	if len(stagedRunRec.Command) == 0 {
		return fmt.Errorf("run.json has no command")
	}
	if !slices.Equal(stagedRunRec.Command, meta.Run.Command) {
		return fmt.Errorf("run.json command does not match the bundle envelope")
	}
	if stagedRunRec.Name != meta.Run.Name {
		return fmt.Errorf("run.json name %q does not match the bundle envelope name %q", stagedRunRec.Name, meta.Run.Name)
	}
	if err := validateStepChangePaths(meta.Step, "exported step"); err != nil {
		return err
	}
	stepFiles, _ := filepath.Glob(filepath.Join(stagedRun, "steps", "*.json"))
	var stagedSteps []session.Step
	seenIdx := map[int]bool{}
	for _, sf := range stepFiles {
		b, err := os.ReadFile(sf)
		if err != nil {
			return err
		}
		var s session.Step
		if err := json.Unmarshal(b, &s); err != nil {
			return fmt.Errorf("bad step file %s: %w", filepath.Base(sf), err)
		}
		fileIdx, ferr := strconv.Atoi(strings.TrimSuffix(filepath.Base(sf), ".json"))
		if ferr != nil || s.Index != fileIdx {
			return fmt.Errorf("step file %s has mismatched index %d", filepath.Base(sf), s.Index)
		}
		if seenIdx[s.Index] {
			return fmt.Errorf("duplicate step index %d", s.Index)
		}
		seenIdx[s.Index] = true
		if s.RunID != meta.Run.ID {
			return fmt.Errorf("step %d belongs to run %q, not %q", s.Index, s.RunID, meta.Run.ID)
		}
		if err := validateManifest(s.Manifest, "step "+filepath.Base(sf), patterns); err != nil {
			return err
		}
		if err := validateStepChangePaths(s, "step "+filepath.Base(sf)); err != nil {
			return err
		}
		stagedSteps = append(stagedSteps, s)
	}
	// The envelope's exported step must be one of the staged steps, verbatim.
	envStepFound := false
	for _, s := range stagedSteps {
		if s.Index == meta.Step.Index && s.RunID == meta.Step.RunID {
			if !manifestsEqual(s.Manifest, meta.Step.Manifest) {
				return fmt.Errorf("envelope step %s does not match staged step manifest", meta.Step.ID())
			}
			envStepFound = true
		}
	}
	if !envStepFound {
		return fmt.Errorf("envelope step %s (index %d) not found among staged steps", meta.Step.ID(), meta.Step.Index)
	}
	stagedBlobSet := map[string]bool{}
	for _, bf := range blobFiles {
		base := filepath.Base(bf)
		if !store.ValidHash(base) {
			return fmt.Errorf("invalid blob name %q", base)
		}
		actual, err := store.HashFile(bf)
		if err != nil {
			return err
		}
		if actual != base {
			return fmt.Errorf("blob %s does not match its content hash", base)
		}
		stagedBlobSet[base] = true
	}
	// Completeness: every blob any manifest references must be in the
	// bundle or already in the local store — otherwise the imported run
	// would be unrestorable. Checked before anything is committed.
	referenced := map[string]bool{}
	for _, s := range stagedSteps {
		for _, en := range s.Manifest.Files {
			referenced[en.Hash] = true
		}
	}
	for _, en := range meta.Step.Manifest.Files {
		referenced[en.Hash] = true
	}
	for h := range referenced {
		if !stagedBlobSet[h] && !e.st.Has(h) {
			return fmt.Errorf("manifest references missing blob %s (not in bundle or local store)", h[:12]+"…")
		}
	}

	// Phase 3: commit — blobs into the content-addressable store (deduped),
	// then the run directory via rename when its id is new.
	for _, bf := range blobFiles {
		if _, err := e.st.PutFile(bf); err != nil {
			return err
		}
	}
	dstRun := filepath.Join(e.rwDir, "runs", meta.Run.ID)
	installed := false
	if _, err := os.Stat(dstRun); os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(dstRun), 0o755); err != nil {
			return err
		}
		if err := os.Rename(stagedRun, dstRun); err != nil {
			return fmt.Errorf("installing run: %w", err)
		}
		installed = true
	}
	fmt.Fprintf(stdout, "imported bundle: run %s, exported step %s (index %d), %d blobs verified\n",
		meta.Run.ID, meta.Step.ID(), meta.Step.Index, len(blobFiles))
	if installed {
		fmt.Fprintf(stdout, "run installed — see it with `agent-rewind list`, jump with `agent-rewind %s --yes`\n", meta.Step.ID())
	} else {
		fmt.Fprintf(stdout, "run already present locally; blobs merged into the store\n")
	}
	return nil
}
