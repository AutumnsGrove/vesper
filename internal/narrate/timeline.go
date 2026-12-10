package narrate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/AutumnsGrove/vesper/internal/store"
)

// keepAssemblies is how many cached files of one chapter survive a new build. A chapter that is still being
// narrated gets a new file every time it grows, and a player may still be reading from the one before.
const keepAssemblies = 3

// Failures the API reports as itself rather than as a generic 500.
var (
	// ErrMixedFormats is a chapter whose segments cannot be appended: MP3 frame concatenation is exact only at
	// one bitrate and sample rate (AGENTS.md, D5, D13).
	ErrMixedFormats = errors.New("this chapter mixes audio formats and cannot be joined into one file")
	// ErrAudioMissing is a segment whose row is there and whose file is not. It is a cache miss, never
	// corruption, and the answer is to fetch it back from the vault, not to synthesise it again (AGENTS.md).
	// The fetch arrives with the vault slice, so for now it is reported.
	ErrAudioMissing = errors.New("a recording is missing from this box's disk; the vault fetch is not built yet")
)

// Word is one word of a chapter's timeline: byte offsets into the document text and milliseconds into the
// chapter's audio, plus where the word lives for resume (a chunk index and the word's place in that chunk).
type Word struct {
	Start   int
	End     int
	StartMS int
	EndMS   int
	Chunk   int
	Index   int
}

// Timeline is what the player needs to read one chapter along with its audio.
type Timeline struct {
	Chapter store.Chapter
	Spec    Spec
	// Chunks is how many sentences the chapter has to narrate, and Narrated how many, from the start, are
	// ready. The audio covers exactly the narrated ones, so the player can start before the rest exist.
	Chunks   int
	Narrated int
	// Audio is the hash of the chapter file, the last part of its URL. Empty when nothing is narrated yet.
	Audio      string
	AudioBytes int
	DurationMS int
	Words      []Word
}

// Ready is whether the whole chapter is narrated.
func (t Timeline) Ready() bool { return t.Narrated == t.Chunks }

// Timeline assembles the narrated start of a chapter and its word times. A chapter is joined from the leading
// run of sentences that have segments, because audio with a hole in it would put the highlight on the wrong
// word from there on; the rest follows as the queue fills it in.
func (s *Service) Timeline(ctx context.Context, docID string, chapterIdx int, spec Spec) (Timeline, error) {
	chapters, err := s.Store.Chapters(ctx, docID)
	if err != nil {
		return Timeline{}, err
	}
	if chapterIdx < 0 || chapterIdx >= len(chapters) {
		return Timeline{}, store.ErrNotFound
	}
	chapter := chapters[chapterIdx]
	chunks, err := s.Store.Chunks(ctx, docID, chapterIdx)
	if err != nil {
		return Timeline{}, err
	}

	segSpec := SegmentSpecJSON(spec.Model, spec.Voice)
	var speakable []store.Chunk
	var ids []string
	for _, k := range chunks {
		if Speakable(k.Text) {
			speakable = append(speakable, k)
			ids = append(ids, SegmentID(k.Text, segSpec))
		}
	}
	segs, err := s.Store.Segments(ctx, ids)
	if err != nil {
		return Timeline{}, err
	}

	tl := Timeline{Chapter: chapter, Spec: spec, Chunks: len(speakable)}
	var used []store.Segment
	offset := 0
	for i, k := range speakable {
		seg, ok := segs[ids[i]]
		if !ok {
			break
		}
		if len(used) > 0 && (seg.SampleRate != used[0].SampleRate || seg.Bitrate != used[0].Bitrate) {
			return Timeline{}, ErrMixedFormats
		}
		var timing []Timing
		if err = json.Unmarshal([]byte(seg.TimingJSON), &timing); err != nil {
			return Timeline{}, fmt.Errorf("segment %s has unreadable timing: %w", seg.ID, err)
		}
		for n, w := range timing {
			tl.Words = append(tl.Words, Word{
				Start: k.Start + w[0], End: k.Start + w[1],
				StartMS: offset + w[2], EndMS: offset + w[3],
				Chunk: k.Idx, Index: n,
			})
		}
		offset += seg.DurationMS
		used = append(used, seg)
	}
	tl.Narrated = len(used)
	tl.DurationMS = offset
	if len(used) == 0 {
		return tl, nil
	}

	hash, size, err := s.assemble(ctx, chapter, used)
	if err != nil {
		return Timeline{}, err
	}
	tl.Audio, tl.AudioBytes = hash, size
	return tl, nil
}

// assemble returns the hash and size of the joined file for these segments, building it if it is not already
// there. The hash is of the ordered segment ids, so the same set is the same file and a changed set can never
// be mistaken for an old one: that is what makes the URL safe to cache forever.
func (s *Service) assemble(ctx context.Context, chapter store.Chapter, segs []store.Segment) (string, int, error) {
	sum := sha256.New()
	for _, g := range segs {
		sum.Write([]byte(g.ID))
		sum.Write([]byte{'\n'})
	}
	hash := hex.EncodeToString(sum.Sum(nil))
	rel := filepath.Join(AssemblyDir, hash+".mp3")
	abs := filepath.Join(s.DataDir, rel)

	if a, err := s.Store.AssemblyByHash(ctx, hash); err == nil {
		if info, statErr := os.Stat(filepath.Join(s.DataDir, a.Path)); statErr == nil && info.Size() == int64(a.Bytes) {
			return hash, a.Bytes, nil
		}
	}

	size, err := s.join(abs, segs)
	if err != nil {
		return "", 0, err
	}
	if err := s.Store.PutAssembly(ctx, store.Assembly{ChapterID: chapter.ID, Hash: hash, Path: rel, Bytes: size}, s.now()); err != nil {
		return "", 0, err
	}
	s.prune(ctx, chapter.ID)
	return hash, size, nil
}

// join concatenates the segments' files, which is the whole of D5: no decoder, no encoder, no ffmpeg.
func (s *Service) join(dest string, segs []store.Segment) (int, error) {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, audioDirMode); err != nil {
		return 0, fmt.Errorf("create %s: %w", dir, err)
	}
	// One temp file per call, not a fixed name beside the destination: two requests for a chapter that is not
	// cached yet build the same file at the same time, and whichever renames the shared temp first makes the
	// other's rename fail with ENOENT. The name is kept in the same directory so the rename stays atomic.
	out, err := os.CreateTemp(dir, filepath.Base(dest)+".*.tmp")
	if err != nil {
		return 0, fmt.Errorf("create a temp file in %s: %w", dir, err)
	}
	tmp := out.Name()
	cleanup := func(err error) (int, error) {
		_ = out.Close()
		_ = os.Remove(tmp)
		return 0, err
	}

	total := 0
	for _, g := range segs {
		in, err := os.Open(filepath.Join(s.DataDir, g.AudioPath))
		if errors.Is(err, os.ErrNotExist) {
			return cleanup(fmt.Errorf("%w (segment %s)", ErrAudioMissing, g.ID[:12]))
		}
		if err != nil {
			return cleanup(fmt.Errorf("open segment %s: %w", g.ID[:12], err))
		}
		n, err := io.Copy(out, in)
		_ = in.Close()
		if err != nil {
			return cleanup(fmt.Errorf("copy segment %s: %w", g.ID[:12], err))
		}
		total += int(n)
	}
	if err := out.Close(); err != nil {
		return cleanup(fmt.Errorf("close %s: %w", tmp, err))
	}
	if err := os.Rename(tmp, dest); err != nil {
		return cleanup(fmt.Errorf("move %s into place: %w", dest, err))
	}
	return total, nil
}

// prune drops all but the newest few cached files of a chapter. A file is removed from disk only when no
// other chapter's row points at it, since two chapters with identical sentences share one.
func (s *Service) prune(ctx context.Context, chapterID string) {
	all, err := s.Store.AssembliesOf(ctx, chapterID)
	if err != nil || len(all) <= keepAssemblies {
		return
	}
	for _, old := range all[keepAssemblies:] {
		if err := s.Store.DeleteAssembly(ctx, old.ChapterID, old.Hash); err != nil {
			s.log().Warn("could not forget an old assembly", "hash", old.Hash, "error", err)
			continue
		}
		if _, err := s.Store.AssemblyByHash(ctx, old.Hash); err == nil {
			continue // another chapter still uses it
		}
		if err := os.Remove(filepath.Join(s.DataDir, old.Path)); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.log().Warn("could not remove an old assembly", "path", old.Path, "error", err)
		}
	}
}

// OpenAudio returns the file behind a stored path, refusing anything that resolves outside the data
// directory. The path comes from the database, which this process wrote, but a path that ever came from
// anywhere else would be a way to read the box.
func (s *Service) OpenAudio(rel string) (*os.File, error) {
	clean := filepath.Clean(rel)
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("audio path %q is outside the data directory", rel)
	}
	f, err := os.Open(filepath.Join(s.DataDir, clean))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrAudioMissing
	}
	return f, err
}

// Narration is how much of a whole document has a recording in one voice, for a library row.
type Narration struct {
	// Chunks is every chunk of the document and Done how many need nothing more: those with a recording, and
	// those with nothing to say, which downstream treat as already done (Speakable).
	Chunks int
	Done   int
	// DurationMS is the recorded length so far, across all chapters.
	DurationMS int
}

// Complete is whether every chunk is done. A document with no chunks is not.
func (n Narration) Complete() bool { return n.Chunks > 0 && n.Done == n.Chunks }

// Narration measures how much of a whole document is recorded in spec's model and voice, without assembling
// or reading any audio. It is the cheap sibling of Timeline: it counts what Timeline would join.
func (s *Service) Narration(ctx context.Context, docID string, spec Spec) (Narration, error) {
	all, err := s.Narrations(ctx, []string{docID}, spec)
	if err != nil {
		return Narration{}, err
	}
	return all[docID], nil
}

// ChapterNarration is Narration for each chapter, indexed by chapter. A chapter with no chunks is there, as
// zeroes, so the index always matches the chapter. It is the same measurement as Narrations, split by chapter.
func (s *Service) ChapterNarration(ctx context.Context, docID string, spec Spec) ([]Narration, error) {
	chapters, err := s.Store.Chapters(ctx, docID)
	if err != nil {
		return nil, err
	}
	readings, err := s.Store.Readings(ctx, []string{docID}, SegmentSpecJSON(spec.Model, spec.Voice))
	if err != nil {
		return nil, err
	}
	out := make([]Narration, len(chapters))
	for _, r := range readings {
		if r.Chapter < 0 || r.Chapter >= len(out) {
			continue
		}
		n := &out[r.Chapter]
		n.Chunks++
		switch {
		case r.Narrated:
			n.Done++
			n.DurationMS += r.DurationMS
		case !Speakable(r.Text):
			// Nothing to say, so nothing to record: already done, as the job queue treats it.
			n.Done++
		}
	}
	return out, nil
}

// Narrations is Narration for a page of documents in one pass, so listing the shelf does not read and hash every
// chunk of every book once per row. Two sentences with the same text share one segment (D10), so this counts by
// chunk, not by distinct text: a document that repeats a sentence is complete when both places are recorded.
func (s *Service) Narrations(ctx context.Context, docIDs []string, spec Spec) (map[string]Narration, error) {
	out := make(map[string]Narration, len(docIDs))
	if len(docIDs) == 0 {
		return out, nil
	}
	readings, err := s.Store.Readings(ctx, docIDs, SegmentSpecJSON(spec.Model, spec.Voice))
	if err != nil {
		return nil, err
	}
	for _, r := range readings {
		n := out[r.DocID]
		n.Chunks++
		switch {
		case r.Narrated:
			n.Done++
			n.DurationMS += r.DurationMS
		case !Speakable(r.Text):
			// Nothing to say, so nothing to record: already done, as the job queue treats it.
			n.Done++
		}
		out[r.DocID] = n
	}
	return out, nil
}
