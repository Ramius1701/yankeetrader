package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/robbiew/yankeetrader/internal/door"
	"github.com/robbiew/yankeetrader/internal/game"
	"github.com/robbiew/yankeetrader/internal/store"
)

// A board that has stopped answering must not hold the caller's node.
const scoreTimeout = 3 * time.Second

// runReportingScore plays a session, then sends its score to the RedialBBS door
// kit however the session ended. The kit keeps each caller's best score and
// knows who the caller is, so no name is sent: an in-game alias stays private.
// Reporting is extra. A failure is logged and never changes the outcome.
func runReportingScore(s door.Session) error {
	api, token := os.Getenv("REDIAL_API"), os.Getenv("REDIAL_DOOR_TOKEN")
	if api == "" || token == "" {
		return s.Run() // another BBS, a local game, or the board's web server is off
	}
	var win *game.SeasonResult
	s.OnGenesis = func(out game.GenesisReceipt) { win = &out.Result }
	err := s.Run()
	score, detail, scoreErr := finalScore(s.Store, s.Identity, win)
	if scoreErr == nil && score > 0 {
		scoreErr = reportScore(api, token, score, detail)
	}
	if scoreErr != nil {
		fmt.Fprintln(os.Stderr, "score not reported:", scoreErr)
	}
	return err
}

// finalScore is zero when the caller has no living ship to score. Winning a
// season replaces the world, so a winner's score comes from the saved result.
func finalScore(st store.Store, identity string, win *game.SeasonResult) (int64, string, error) {
	if win != nil {
		return win.Score, fmt.Sprintf("Won season %d, %s", win.Season, portCount(win.Ports)), nil
	}
	w, err := st.View()
	if err != nil {
		return 0, "", err
	}
	for id, p := range w.Players {
		if p.Identity != identity {
			continue
		}
		report, err := w.PlayerRankings(id, false)
		if err != nil {
			return 0, "", err
		}
		for _, row := range report.Players {
			if row.ID == id {
				return row.Score, fmt.Sprintf("Season %d, %s", w.Season, portCount(row.Ports)), nil
			}
		}
	}
	return 0, "", nil
}

func portCount(n int) string {
	if n == 1 {
		return "1 port"
	}
	return fmt.Sprintf("%d ports", n)
}

func reportScore(api, token string, score int64, detail string) error {
	target, err := url.Parse(strings.TrimRight(api, "/") + "/score")
	if err != nil {
		return errors.New("REDIAL_API is not an address")
	}
	// The kit only answers this computer, so the token never goes anywhere else.
	ip := net.ParseIP(target.Hostname())
	if target.Scheme != "http" && target.Scheme != "https" || !strings.EqualFold(target.Hostname(), "localhost") && (ip == nil || !ip.IsLoopback()) {
		return errors.New("REDIAL_API is not on this computer")
	}
	body, err := json.Marshal(map[string]any{"value": score, "detail": detail})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), scoreTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Door-Token", token)
	client := http.Client{
		Transport:     &http.Transport{DisableKeepAlives: true}, // no proxy
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("the board answered %s", response.Status)
	}
	return nil
}
