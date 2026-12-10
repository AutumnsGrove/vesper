package voice

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

const sentence = "The curb was wet."

// goodResponse is the shape docs/spikes/2026-12-08-x1-read-along.md recorded from the real box, with the
// float32 noise it really has, and a separate punctuation token the timeline must drop.
func goodResponse() map[string]any {
	return map[string]any{
		"model": "kokoro-82m", "engine": "kokoro", "voice": "af_heart", "format": "mp3",
		"sample_rate": 24000, "channels": 1, "bitrate_kbps": 128, "duration_s": 1.5042, "speak_ms": 645,
		"text": sentence,
		"timings": []map[string]any{
			{"text": "The", "start": 0, "end": 3, "t_start": 0.25, "t_end": 0.3499999940395355},
			{"text": "curb", "start": 4, "end": 8, "t_start": 0.35, "t_end": 0.6875},
			{"text": "was", "start": 9, "end": 12, "t_start": 0.6875, "t_end": 0.8625},
			{"text": "wet", "start": 13, "end": 16, "t_start": 0.8625, "t_end": 1.3},
			{"text": ".", "start": 16, "end": 17, "t_start": 1.3, "t_end": 1.3},
		},
		"audio": base64.StdEncoding.EncodeToString([]byte("ID3 not really an mp3")),
	}
}

// serve starts a fake voice box and returns a driver pointed at it.
func serve(t *testing.T, handler http.HandlerFunc) *Box {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	box, err := NewBox(srv.URL+"/", "", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	return box
}

func timed(body any, code int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(body)
	}
}

func TestSpeakReturnsTheAudioAndRoundedWordTimes(t *testing.T) {
	var sent timedRequest
	var path string
	box := serve(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&sent)
		timed(goodResponse(), http.StatusOK)(w, r)
	})

	res, err := box.Speak(t.Context(), Request{Text: sentence, Model: ModelKokoro, Voice: "af_heart"})
	if err != nil {
		t.Fatal(err)
	}

	if path != "/v1/audio/speech/timed" {
		t.Errorf("path = %q, want the timed endpoint (D14)", path)
	}
	if sent.ResponseFormat != "mp3" || sent.Voice != "af_heart" || sent.Input != sentence {
		t.Errorf("request = %+v, want mp3, af_heart and the text", sent)
	}
	if len(res.Words) != 4 {
		t.Fatalf("%d words, want 4: the punctuation token must not be in the timeline", len(res.Words))
	}
	if got := res.Words[0]; got.StartMS != 250 || got.EndMS != 350 {
		t.Errorf("first word times = %d..%d ms, want 250..350 (float noise rounded away)", got.StartMS, got.EndMS)
	}
	for _, w := range res.Words {
		if w.Start >= w.End || sentence[w.Start:w.End] == "" {
			t.Errorf("word %+v does not slice the text", w)
		}
	}
	if res.DurationMS != 1504 || res.SampleRate != 24000 || res.BitrateKbps != 128 || res.Channels != 1 {
		t.Errorf("audio facts = %dms %dHz %dkbps %dch, want what the box said it produced", res.DurationMS, res.SampleRate, res.BitrateKbps, res.Channels)
	}
	if string(res.Audio) != "ID3 not really an mp3" {
		t.Error("audio was not decoded")
	}
}

func TestSpeakRefusesAnAnswerItCannotTrust(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(m map[string]any)
		want   string
	}{
		{"timing past the end of the text", func(m map[string]any) {
			m["timings"] = []map[string]any{{"text": "x", "start": 0, "end": 99, "t_start": 0, "t_end": 1}}
		}, "outside the text"},
		{"no timings at all", func(m map[string]any) { m["timings"] = []map[string]any{} }, "no word timings"},
		{"words out of order", func(m map[string]any) {
			m["timings"] = []map[string]any{
				{"text": "curb", "start": 4, "end": 8, "t_start": 0.5, "t_end": 0.6},
				{"text": "The", "start": 0, "end": 3, "t_start": 0.1, "t_end": 0.2},
			}
		}, "out of order"},
		{"a word that ends before it starts", func(m map[string]any) {
			m["timings"] = []map[string]any{{"text": "The", "start": 0, "end": 3, "t_start": 0.5, "t_end": 0.1}}
		}, "ends before it starts"},
		{"different text echoed back", func(m map[string]any) { m["text"] = "Something else." }, "different text"},
		{"not mp3", func(m map[string]any) { m["format"] = "wav" }, "want mp3"},
		{"no audio", func(m map[string]any) { m["audio"] = "" }, "no audio"},
		{"audio that is not base64", func(m map[string]any) { m["audio"] = "!!!" }, "not base64"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := goodResponse()
			tt.mutate(body)
			box := serve(t, timed(body, http.StatusOK))

			_, err := box.Speak(t.Context(), Request{Text: sentence, Model: ModelKokoro, Voice: "af_heart"})

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want it to mention %q", err, tt.want)
			}
			if errors.Is(err, ErrRejected) {
				t.Error("a broken answer was reported as the request's fault, which would stop the chain instead of moving on")
			}
		})
	}
}

func TestStatusesAreSortedIntoTheRequestsFaultAndTheBoxes(t *testing.T) {
	tests := []struct {
		code     int
		rejected bool
	}{
		{http.StatusBadRequest, true},
		{http.StatusNotFound, true},
		{http.StatusUnprocessableEntity, true},
		{http.StatusServiceUnavailable, false}, // the model is still loading
		{http.StatusInternalServerError, false},
		{http.StatusBadGateway, false},
	}
	for _, tt := range tests {
		box := serve(t, timed(map[string]string{"detail": "because"}, tt.code))

		_, err := box.Speak(t.Context(), Request{Text: sentence, Model: ModelKokoro, Voice: "af_heart"})

		if err == nil {
			t.Fatalf("HTTP %d gave no error", tt.code)
		}
		if got := errors.Is(err, ErrRejected); got != tt.rejected {
			t.Errorf("HTTP %d: rejected = %v, want %v (%v)", tt.code, got, tt.rejected, err)
		}
		if !strings.Contains(err.Error(), "because") {
			t.Errorf("HTTP %d: the box's own reason is missing from %q", tt.code, err)
		}
	}
}

func TestProbeAcceptsOnlyAReadyBox(t *testing.T) {
	tests := []struct {
		name    string
		status  string
		code    int
		wantErr bool
	}{
		{"ready", "ok", http.StatusOK, false},
		{"still loading", "loading", http.StatusOK, true},
		{"failed to load", "error", http.StatusOK, true},
		{"ok in the body but an error code", "ok", http.StatusInternalServerError, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			box := serve(t, timed(map[string]any{"status": tt.status, "version": "1"}, tt.code))
			if err := box.Probe(t.Context()); (err != nil) != tt.wantErr {
				t.Errorf("Probe error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestProbeOfSomethingThatIsNotAVoiceBox(t *testing.T) {
	box := serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>hello</html>")) })
	if err := box.Probe(t.Context()); err == nil {
		t.Error("an HTML page passed the probe")
	}
}

func TestProbeIsCutOffByItsDeadline(t *testing.T) {
	release := make(chan struct{})
	box := serve(t, func(http.ResponseWriter, *http.Request) { <-release })
	t.Cleanup(func() { close(release) })
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()

	if err := box.Probe(ctx); err == nil {
		t.Error("a box that never answers passed the probe")
	}
}

func TestTheKeyIsSentOnlyWhenOneIsConfigured(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("Authorization"))
		timed(map[string]string{"status": "ok"}, http.StatusOK)(w, r)
	}))
	t.Cleanup(srv.Close)

	for _, key := range []string{"", "s3cret"} {
		box, err := NewBox(srv.URL, key, srv.Client())
		if err != nil {
			t.Fatal(err)
		}
		if err := box.Probe(t.Context()); err != nil {
			t.Fatal(err)
		}
	}

	if got[0] != "" || got[1] != "Bearer s3cret" {
		t.Errorf("Authorization headers = %q, want none and then the bearer key", got)
	}
}

func TestNewBoxRejectsAddressesItCannotUse(t *testing.T) {
	for _, bad := range []string{"", "air", "ftp://air:8880", "http://", "://x"} {
		if _, err := NewBox(bad, "", nil); err == nil {
			t.Errorf("NewBox(%q) accepted it", bad)
		}
	}
	box, err := NewBox(" https://air.example.ts.net:8880/ ", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if box.Name() != "air.example.ts.net:8880" {
		t.Errorf("Name = %q, want the host and nothing else", box.Name())
	}
}

func TestVoicesAreTheOnesTheBoxHasCached(t *testing.T) {
	box := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/voices" {
			t.Errorf("asked %s, want the voices endpoint", r.URL.Path)
		}
		timed(map[string]any{"voices": []map[string]string{{"id": "af_heart"}, {"id": "am_adam"}}}, http.StatusOK)(w, r)
	})

	got, err := box.Voices(t.Context())

	if err != nil || len(got) != 2 || got[0] != "af_heart" || got[1] != "am_adam" {
		t.Fatalf("Voices = %v, %v", got, err)
	}
	if c := box.Capability(); c.Timings != "word" || c.CostPerAudioHourUSD != 0 {
		t.Errorf("capability = %+v, want native word timings at no cost", c)
	}
}

func TestVoicesReportsABoxThatCannotSay(t *testing.T) {
	box := serve(t, timed(map[string]string{"detail": "model is still loading"}, http.StatusServiceUnavailable))
	if _, err := box.Voices(t.Context()); err == nil {
		t.Error("a 503 produced a voice list")
	}
}

// The box counts characters, because it is Python and indexes a str (voicebox/README.md). Everything after
// the driver counts bytes, because Go does and so does the API. The two agree on ASCII and drift by one for
// every accent and two for every curly quote, which is most of a novel, so the conversion has its own test
// with text that is not ASCII.
func TestSpeakConvertsTheBoxsCharacterOffsetsToBytes(t *testing.T) {
	const text = "Café “wet” now."
	body := goodResponse()
	body["text"] = text
	body["timings"] = []map[string]any{
		{"text": "Café", "start": 0, "end": 4, "t_start": 0.0, "t_end": 0.4},
		{"text": "wet", "start": 6, "end": 9, "t_start": 0.4, "t_end": 0.7},
		{"text": "now", "start": 11, "end": 14, "t_start": 0.7, "t_end": 1.0},
		{"text": ".", "start": 14, "end": 15, "t_start": 1.0, "t_end": 1.0},
	}
	box := serve(t, timed(body, http.StatusOK))

	res, err := box.Speak(t.Context(), Request{Text: text, Model: ModelKokoro, Voice: "af_heart"})
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, w := range res.Words {
		got = append(got, text[w.Start:w.End])
	}
	if want := []string{"Café", "wet", "now"}; !slices.Equal(got, want) {
		t.Errorf("words = %q, want %q: the offsets were read as bytes", got, want)
	}
}

func TestSpeakRefusesACharacterOffsetPastTheEndOfTheText(t *testing.T) {
	const text = "Café"
	body := goodResponse()
	body["text"] = text
	// 5 is the byte length of the text and one past its character length: it must not slip through.
	body["timings"] = []map[string]any{{"text": "Café", "start": 0, "end": 5, "t_start": 0.0, "t_end": 0.4}}
	box := serve(t, timed(body, http.StatusOK))

	if _, err := box.Speak(t.Context(), Request{Text: text, Model: ModelKokoro, Voice: "af_heart"}); err == nil {
		t.Fatal("a timing past the last character was accepted")
	}
}
