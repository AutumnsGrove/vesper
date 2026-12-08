// X1: the throwaway spike. Not product code, not in internal/, not imported
// by anything. It exists to answer one question with real audio:
//
//	does the word under the cursor match the word you can hear?
//
// It asks the voice box for a paragraph one sentence at a time, concatenates
// the MP3 frames, and bakes a static page with the timeline already in it.
// No server, no database, no queue, no Svelte.
package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const paragraph = `The Mole had been working very hard all the morning, spring-cleaning his little home.
First with brooms, then with dusters; then on ladders and steps and chairs, with a brush and a pail of whitewash, till he had dust in his throat and eyes, and splashes of whitewash all over his black fur, and an aching back and weary arms.
Spring was moving in the air above and in the earth below and around him, penetrating even his dark and lowly little house with its spirit of divine discontent and longing.
It was small wonder, then, that he suddenly flung down his brush on the floor, said "Bother!" and "O blow!" and also "Hang spring-cleaning!", and bolted out of the house without even waiting to put on his coat.`

// A spike-grade sentence splitter. The real normaliser is a later slice; this
// only has to be good enough to cut a paragraph into 3 to 8 second jobs.
//
// The interesting rule, which survives the spike: punctuation inside a closing
// quote is not a sentence end unless what follows actually starts a new
// sentence. `said "Bother!" and also` is one sentence; `said "Bother!" Then he`
// is two. Lower case (or a continuation word) means carry on.
var sentenceEnd = regexp.MustCompile(`[.!?]["”’)]*\s+`)

func startsSentence(text string, at int) bool {
	for i := at; i < len(text); i++ {
		switch c := text[i]; {
		case c == ' ' || c == '\t' || c == '\n':
			continue
		case c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
			return true
		case strings.ContainsRune(`"“'‘([*—_`, rune(c)):
			// A quote or dash may open the next sentence, or may still belong to
			// this one. It cannot end a sentence, so keep looking.
			return true
		default:
			return false
		}
	}
	return true
}

type timedRequest struct {
	Model string `json:"model,omitempty"`
	Input string `json:"input"`
	Voice string `json:"voice"`
}

type word struct {
	Text   string  `json:"text"`
	Start  int     `json:"start"`
	End    int     `json:"end"`
	TStart float64 `json:"t_start"`
	TEnd   float64 `json:"t_end"`
}

type timedResponse struct {
	DurationS float64 `json:"duration_s"`
	SpeakMS   int     `json:"speak_ms"`
	SampleR   int     `json:"sample_rate"`
	Timings   []word  `json:"timings"`
	Audio     string  `json:"audio"`
}

// placed is a word in paragraph coordinates: offsets into the whole
// paragraph, times into the assembled chapter MP3.
type placed struct {
	Text   string  `json:"t"`
	Start  int     `json:"s"`
	End    int     `json:"e"`
	TStart float64 `json:"a"`
	TEnd   float64 `json:"b"`
}

func main() {
	var (
		base  = flag.String("voicebox", "http://127.0.0.1:8880", "voice box base URL")
		voice = flag.String("voice", "af_heart", "voice id")
		out   = flag.String("out", "docs/spikes/x1", "output directory")
	)
	flag.Parse()

	sentences := splitSentences(paragraph)
	fmt.Printf("%d sentences, %d characters\n", len(sentences), len(paragraph))

	client := &http.Client{Timeout: 90 * time.Second}
	var (
		audio    []byte
		timeline = make([]placed, 0, 256)
		clock    float64
		totalMS  int
	)

	for i, sentence := range sentences {
		text := sentence.Text
		resp, err := speak(client, *base, *voice, text)
		if err != nil {
			log.Fatalf("sentence %d: %v", i, err)
		}
		frames, err := base64.StdEncoding.DecodeString(resp.Audio)
		if err != nil {
			log.Fatalf("sentence %d: decode audio: %v", i, err)
		}
		audio = append(audio, frames...)
		totalMS += resp.SpeakMS

		for _, w := range resp.Timings {
			timeline = append(timeline, placed{
				Text:   w.Text,
				Start:  sentence.Offset + w.Start,
				End:    sentence.Offset + w.End,
				TStart: round(clock + w.TStart),
				TEnd:   round(clock + w.TEnd),
			})
		}

		fmt.Printf("  %2d  %5.2fs audio  %4dms  %2d words  %q\n",
			i+1, resp.DurationS, resp.SpeakMS, len(resp.Timings), truncate(text, 46))
		clock += resp.DurationS
	}

	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	mp3 := filepath.Join(*out, "paragraph.mp3")
	if err := os.WriteFile(mp3, audio, 0o644); err != nil {
		log.Fatal(err)
	}

	page, err := render(timeline, clock)
	if err != nil {
		log.Fatal(err)
	}
	htmlPath := filepath.Join(*out, "index.html")
	if err := os.WriteFile(htmlPath, page, 0o644); err != nil {
		log.Fatal(err)
	}

	fmt.Printf("\nchapter: %.3fs, %d bytes of MP3, %d words on the timeline\n",
		clock, len(audio), len(timeline))
	fmt.Printf("synthesis: %d ms for %.3fs of audio (RTF %.3f)\n",
		totalMS, clock, float64(totalMS)/1000/clock)
	fmt.Printf("wrote %s and %s\n", mp3, htmlPath)
}

func speak(c *http.Client, base, voice, text string) (timedResponse, error) {
	body, err := json.Marshal(timedRequest{Model: "kokoro-82m", Input: text, Voice: voice})
	if err != nil {
		return timedResponse{}, err
	}
	req, err := http.NewRequest(http.MethodPost, base+"/v1/audio/speech/timed", bytes.NewReader(body))
	if err != nil {
		return timedResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	res, err := c.Do(req)
	if err != nil {
		return timedResponse{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var e struct {
			Detail string `json:"detail"`
		}
		_ = json.NewDecoder(res.Body).Decode(&e)
		return timedResponse{}, fmt.Errorf("%s: %s", res.Status, e.Detail)
	}

	var out timedResponse
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return timedResponse{}, fmt.Errorf("decode: %w", err)
	}
	return out, nil
}

type sentence struct {
	Text   string
	Offset int
}

func splitSentences(text string) []sentence {
	var out []sentence
	start := 0
	for _, loc := range sentenceEnd.FindAllStringIndex(text, -1) {
		if !startsSentence(text, loc[1]) {
			continue
		}
		end := loc[1]
		chunk := strings.TrimRight(text[start:end], " \t\n")
		if strings.TrimSpace(chunk) != "" {
			trimmed := strings.TrimLeft(chunk, " \t\n")
			offset := start + (len(chunk) - len(trimmed))
			out = append(out, sentence{Text: trimmed, Offset: offset})
		}
		start = end
	}
	if rest := strings.TrimSpace(text[start:]); rest != "" {
		offset := start + (len(text[start:]) - len(strings.TrimLeft(text[start:], " \t\n")))
		out = append(out, sentence{Text: rest, Offset: offset})
	}
	return out
}

func render(timeline []placed, duration float64) ([]byte, error) {
	// Spans are built server-side so the page has no rendering step and no
	// layout jank: highlighting is a class toggle on a span that already exists.
	var spans strings.Builder
	for i, w := range timeline {
		fmt.Fprintf(&spans, `<span class="w" data-i="%d">%s</span>`, i, html.EscapeString(w.Text))
		if i+1 < len(timeline) {
			spans.WriteByte(' ')
		}
	}

	raw, err := json.Marshal(timeline)
	if err != nil {
		return nil, err
	}

	page := strings.NewReplacer(
		"{{WORDS}}", spans.String(),
		"{{TIMELINE}}", string(raw),
		"{{DURATION}}", fmt.Sprintf("%.3f", duration),
		"{{COUNT}}", fmt.Sprint(len(timeline)),
	).Replace(indexHTML)
	return []byte(page), nil
}

func round(f float64) float64 {
	return float64(int(f*1000+0.5)) / 1000
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

const indexHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>X1 · read-along spike</title>
<style>
  :root { color-scheme: light dark; }
  * { box-sizing: border-box; }
  body {
    margin: 0 auto; padding: 2rem 1.5rem 8rem; max-width: 46rem;
    font: 400 20px/1.75 ui-serif, Georgia, "Iowan Old Style", serif;
    background: #14120f; color: #f2ede4;
  }
  h1 { font-size: .8rem; font-weight: 600; letter-spacing: .08em; text-transform: uppercase;
       color: #8d8477; margin: 0 0 2rem; }
  #text { margin: 0; }
  .w { border-radius: .18em; padding: .05em 0; transition: background-color 90ms linear, color 90ms linear; }
  .read { color: #8d8477; }
  .now  { background: #f2ede4; color: #14120f; }
  #bar {
    position: fixed; left: 0; right: 0; bottom: 0; padding: .9rem 1.5rem;
    background: #1d1a16; border-top: 1px solid #2c2823; display: flex; gap: 1rem; align-items: center;
  }
  audio { flex: 1; min-width: 0; height: 34px; }
  #meta { font: 500 12px/1.4 ui-monospace, SFMono-Regular, monospace; color: #8d8477; white-space: nowrap; }
  @media (prefers-reduced-motion: reduce) { .w { transition: none; } }
</style>
</head>
<body>
<h1>X1 · read-along · {{COUNT}} words · {{DURATION}}s</h1>
<p id="text">{{WORDS}}</p>
<div id="bar">
  <audio id="audio" src="paragraph.mp3" controls preload="auto"></audio>
  <span id="meta">--</span>
</div>
<script id="timeline" type="application/json">{{TIMELINE}}</script>
<script>
const words = JSON.parse(document.getElementById('timeline').textContent);
const spans = [...document.querySelectorAll('.w')];
const audio = document.getElementById('audio');
const meta  = document.getElementById('meta');
const text  = document.getElementById('text');

// Binary search: the timeline is sorted by start time and never overlaps.
function wordAt(t) {
  let lo = 0, hi = words.length - 1, found = -1;
  while (lo <= hi) {
    const mid = (lo + hi) >> 1;
    if (words[mid].a <= t) { found = mid; lo = mid + 1; } else { hi = mid - 1; }
  }
  if (found < 0) return -1;
  return t <= words[found].b ? found : -1;
}

let current = -1;
function frame() {
  const t = audio.currentTime;
  const i = wordAt(t);
  if (i !== current) {
    if (current >= 0 && spans[current]) spans[current].classList.remove('now');
    if (i >= 0 && spans[i]) {
      spans[i].classList.add('now');
      spans[i].classList.add('read');
      // keep the current line about 60% down the viewport
      const r = spans[i].getBoundingClientRect();
      const target = window.innerHeight * 0.6;
      if (r.top < target - 220 || r.bottom > target + 160) {
        window.scrollBy({ top: r.top - target, behavior: 'smooth' });
      }
    }
    current = i;
    meta.textContent = i >= 0 ? words[i].t : '--';
  }
  requestAnimationFrame(frame);
}
requestAnimationFrame(frame);

// tap a word to seek to it
text.addEventListener('click', (e) => {
  const el = e.target.closest('.w');
  if (!el) return;
  audio.currentTime = words[+el.dataset.i].a;
  audio.play();
});

audio.addEventListener('seeked', () => { current = -1; spans.forEach(s => s.classList.remove('now')); });
</script>
</body>
</html>
`
