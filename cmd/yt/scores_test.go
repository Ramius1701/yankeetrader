package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/robbiew/yankeetrader/internal/door"
	"github.com/robbiew/yankeetrader/internal/game"
	"github.com/robbiew/yankeetrader/internal/store"
)

type scoreTerminal struct{ lines []string }

func (s *scoreTerminal) ReadLine(time.Time) (string, error) {
	if len(s.lines) == 0 {
		return "", io.EOF
	}
	line := s.lines[0]
	s.lines = s.lines[1:]
	return line, nil
}
func (*scoreTerminal) Printf(f string, a ...any) error {
	_, err := fmt.Fprintf(io.Discard, f, a...)
	return err
}

func scoreSession(t *testing.T, lines ...string) door.Session {
	t.Helper()
	st := store.Store{Dir: t.TempDir()}
	w, err := game.New(time.Now().UTC(), 36, 32)
	if err != nil {
		t.Fatal(err)
	}
	if err = st.Create(w); err != nil {
		t.Fatal(err)
	}
	return door.Session{Store: st, Terminal: &scoreTerminal{lines}, Identity: "door32:bbs:7", Alias: "Secret Name", Deadline: time.Now().Add(time.Minute)}
}

type sentScore struct {
	path, token, raw string
	Value            int64
	Detail           string
}

func scoreBoard(t *testing.T, status int) *[]sentScore {
	t.Helper()
	sent := &[]sentScore{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got := sentScore{path: r.Method + " " + r.URL.Path, token: r.Header.Get("X-Door-Token"), raw: string(body)}
		if err := json.Unmarshal(body, &got); err != nil {
			t.Error(err)
		}
		*sent = append(*sent, got)
		w.Header().Set("Location", "http://example.invalid/")
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)
	t.Setenv("REDIAL_API", server.URL+"/api/v1/door")
	t.Setenv("REDIAL_DOOR_TOKEN", "visit-token")
	return sent
}

func TestScoreReportedOnceAfterSession(t *testing.T) {
	for name, lines := range map[string][]string{"quit": {"q"}, "hangup": nil} {
		t.Run(name, func(t *testing.T) {
			sent := scoreBoard(t, http.StatusOK)
			s := scoreSession(t, lines...)
			if err := runReportingScore(s); err != nil {
				t.Fatal(err)
			}
			w, err := s.Store.View()
			if err != nil {
				t.Fatal(err)
			}
			report, err := w.PlayerRankings(1, false)
			if err != nil {
				t.Fatal(err)
			}
			if len(*sent) != 1 {
				t.Fatalf("%d reports", len(*sent))
			}
			got := (*sent)[0]
			if got.path != "POST /api/v1/door/score" || got.token != "visit-token" || got.Value != report.Players[0].Score || got.Value <= 0 || got.Detail != "Season 1, 0 ports" {
				t.Fatalf("%+v", got)
			}
			if strings.Contains(got.raw, "Secret") {
				t.Fatal("in-game alias sent to the board")
			}
		})
	}
}

func TestScoreFailuresNeverChangeTheSession(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusInternalServerError, http.StatusTemporaryRedirect} {
		sent := scoreBoard(t, status)
		if err := runReportingScore(scoreSession(t, "q")); err != nil || len(*sent) != 1 {
			t.Fatal(status, err, len(*sent))
		}
	}
	t.Setenv("REDIAL_API", "http://127.0.0.1:1/api/v1/door")
	if err := runReportingScore(scoreSession(t, "q")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REDIAL_API", "")
	if err := runReportingScore(scoreSession(t, "q")); err != nil {
		t.Fatal(err)
	}
}

func TestScoreTokenStaysOnThisComputer(t *testing.T) {
	for _, api := range []string{"http://192.0.2.1/api", "http://example.com/api", "http://127.0.0.1.example.com/api", "http://localhost@example.com/api", "file:///c:/x", "nonsense"} {
		if err := reportScore(api, "t", 1, ""); err == nil || !strings.Contains(err.Error(), "not on this computer") {
			t.Errorf("%s: %v", api, err)
		}
	}
}

// Genesis replaces the world, so the winner is no longer in it.
func TestSeasonWinnerReportsSavedResult(t *testing.T) {
	sent := scoreBoard(t, http.StatusOK)
	s := scoreSession(t, "g", "GENESIS", "q")
	if err := s.Store.Update(func(w *game.World) error {
		p, err := w.Join(s.Identity, s.Alias)
		if err != nil {
			return err
		}
		threshold := 20
		w.GenesisPorts = &threshold
		for id, port := range w.Ports {
			if id != 1 && id <= 22 {
				port.Owner = p.ID
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := runReportingScore(s); err != nil {
		t.Fatal(err)
	}
	w, err := s.Store.View()
	if err != nil || len(w.SeasonResults) != 1 {
		t.Fatal("season was not won", err)
	}
	won := w.SeasonResults[0]
	if len(*sent) != 1 || (*sent)[0].Value != won.Score || (*sent)[0].Detail != fmt.Sprintf("Won season 1, %d ports", won.Ports) {
		t.Fatalf("%+v, result %+v", *sent, won)
	}
}
