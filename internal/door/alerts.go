package door

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/robbiew/yankeetrader/internal/game"
	"github.com/robbiew/yankeetrader/internal/store"
)

// alertState is what the caller already knew when the command prompt appeared.
// Nothing the caller does changes the ship while the prompt waits, so any loss
// seen then was caused by someone else.
type alertState struct {
	saved             time.Time
	size              int64
	season            uint64
	generation        uint64
	news              uint64
	fighters, shields int64
	ended             bool
	player            *game.Player // latest known, for drawing the prompt again
}

func newAlertState(w *game.World, p *game.Player) *alertState {
	return &alertState{season: w.Season, generation: p.ShipGeneration, news: w.NextNews, fighters: p.Fighters, shields: p.Shields, player: p}
}

// liveAlerts runs about once a second while the prompt waits. It reads the world
// only after a save. begin clears the way for output; a true result means the
// prompt must be drawn again.
func (s Session) liveAlerts(id int, a *alertState, begin func() error) (bool, error) {
	if a.ended {
		return false, nil
	}
	info, err := os.Stat(filepath.Join(s.Store.Dir, "world.json"))
	if err != nil || info.ModTime().Equal(a.saved) && info.Size() == a.size {
		return false, nil // a failed check waits for the next one
	}
	// The unbound store still reads the world after this login's ship or season
	// has ended, which is exactly when the caller needs to be told.
	w, err := (store.Store{Dir: s.Store.Dir}).View()
	if err != nil {
		return false, nil
	}
	a.saved, a.size = info.ModTime(), info.Size()

	p := w.Players[id]
	if w.Season != a.season || p == nil {
		a.ended = true
		return true, s.alert(begin, "A new season has begun and this login has ended. Reconnect to join it.")
	}
	a.player = p
	lines := alertNews(w, a.news, p.Alias)
	a.news = w.NextNews
	if p.Death != nil || p.ShipGeneration != a.generation {
		a.ended = true
		return true, s.alert(begin, append(lines, "Your ship was destroyed. Reconnect for a replacement.")...)
	}
	lostFighters, lostShields := max(0, a.fighters-p.Fighters), max(0, a.shields-p.Shields)
	a.fighters, a.shields = p.Fighters, p.Shields

	reports, err := w.BattleHistory(id, true)
	if err != nil {
		return false, err
	}
	radio, err := w.RadioHistory(id, 0, 1, true)
	if err != nil {
		return false, err
	}
	hit := lostFighters+lostShields > 0 && len(reports) == 0 // a battle report gives the losses itself
	if len(lines) == 0 && !hit && len(reports) == 0 && len(radio) == 0 {
		return false, nil
	}
	if err = s.alert(begin, lines...); err != nil {
		return true, err
	}
	if hit {
		if err = s.Terminal.Printf("** ALERT: Your ship was attacked! Lost %d fighters and %d shields.\r\nYou have %d fighters and %d shields left.\r\n", lostFighters, lostShields, p.Fighters, p.Shields); err != nil {
			return true, err
		}
	}
	if err = s.battleReports(id, true); err != nil {
		return true, err
	}
	return true, s.deliverRadio(id)
}

func (s Session) alert(begin func() error, lines ...string) error {
	if err := begin(); err != nil {
		return err
	}
	if s.ANSI {
		if err := s.Terminal.Printf("\x1b[0;31m"); err != nil {
			return err
		}
	}
	for _, line := range lines {
		if err := s.Terminal.Printf("** ALERT: %s\r\n", line); err != nil {
			return err
		}
	}
	return nil
}

// alertNews picks the newspaper's public combat entries about this caller. They
// name attackers exactly when the newspaper does, so cloaking loses nothing.
func alertNews(w *game.World, from uint64, alias string) []string {
	lines := []string{}
	for _, e := range w.News {
		if e.ID < from || e.Combat == nil || e.Alias == alias || !strings.EqualFold(e.Combat.Target, alias) {
			continue
		}
		switch e.Combat.Operation {
		case "ship-death", "ports-captured", "missile-ship", "plasma-ship", "sector-destroyed", "sector-surrender":
			lines = append(lines, combatNewsText(e))
		}
	}
	return lines
}
