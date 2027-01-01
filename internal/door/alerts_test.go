package door

import (
	"strings"
	"testing"
	"time"

	"github.com/robbiew/yankeetrader/internal/game"
	"github.com/robbiew/yankeetrader/internal/store"
)

func alertSession(t *testing.T) (Session, store.Store, *scripted, *alertState) {
	t.Helper()
	term := &scripted{}
	s, st := attackSession(t, term) // player 1 Attacker, player 2 Victim
	if err := st.Update(func(w *game.World) error {
		w.Players[2].Fighters, w.Players[2].Shields = 50, 20
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	w, err := st.View()
	if err != nil {
		t.Fatal(err)
	}
	s.Store = st.ForShip(2, w.Players[2].ShipGeneration, w.Season)
	return s, st, term, newAlertState(w, w.Players[2])
}

func checkAlerts(t *testing.T, s Session, term *scripted, a *alertState, want ...string) {
	t.Helper()
	term.output.Reset()
	began := false
	shown, err := s.liveAlerts(2, a, func() error { began = true; return nil })
	if err != nil {
		t.Fatal(err)
	}
	out := term.output.String()
	if shown != (len(want) > 0) || began != shown || !shown && out != "" {
		t.Fatalf("shown %t began %t: %q", shown, began, out)
	}
	for _, text := range want {
		if strings.Count(out, text) != 1 {
			t.Fatalf("want %q once in %q", text, out)
		}
	}
}

func change(t *testing.T, st store.Store, fn func(*game.World) error) {
	t.Helper()
	// Saves closer together than the file clock could look alike; real ones also
	// differ in size or are seen at the next save.
	time.Sleep(20 * time.Millisecond)
	if err := st.Update(fn); err != nil {
		t.Fatal(err)
	}
}

func TestLiveAlertsShowEachEventOnce(t *testing.T) {
	s, st, term, a := alertSession(t)
	checkAlerts(t, s, term, a)
	// Another caller's ordinary play says nothing.
	change(t, st, func(w *game.World) error { w.Players[1].Credits++; return nil })
	checkAlerts(t, s, term, a)
	// Losses are reported, gains are not.
	change(t, st, func(w *game.World) error { w.Players[2].Fighters, w.Players[2].Shields = 41, 5; return nil })
	checkAlerts(t, s, term, a, "Lost 9 fighters and 15 shields.", "You have 41 fighters and 5 shields left.")
	checkAlerts(t, s, term, a)
	change(t, st, func(w *game.World) error { w.Players[2].Fighters = 60; return nil })
	checkAlerts(t, s, term, a)
	change(t, st, func(w *game.World) error { w.Players[2].Fighters = 59; return nil })
	checkAlerts(t, s, term, a, "Lost 1 fighters")
}

func TestLiveAlertsDeliverRadioAndPortSales(t *testing.T) {
	s, st, term, a := alertSession(t)
	sender := s
	sender.Now = time.Now
	sender.Store = st.ForShip(1, 0, 1)
	sender.Terminal = &scripted{lines: []string{"y", "Meet me at Earth", "s"}}
	if err := sender.sendRadio(1, []string{"Victim"}, &[]string{}); err != nil {
		t.Fatal(err)
	}
	checkAlerts(t, s, term, a, "New radio messages:", "From: Attacker", "Meet me at Earth")
	checkAlerts(t, s, term, a) // marked as read, so the next prompt is quiet too
	if err := s.deliverRadio(2); err != nil || term.output.Len() != 0 {
		t.Fatal("message shown twice", err, term.output.String())
	}
	change(t, st, func(w *game.World) error {
		w.Players[1].Sector, w.Players[1].Credits = w.Ports[2].Sector, 500000
		return nil
	})
	w, err := st.View()
	if err != nil {
		t.Fatal(err)
	}
	quote, err := w.QuotePortPurchase(1, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err = st.ForShip(1, 0, 1).PurchasePort(1, quote, time.Now, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	checkAlerts(t, s, term, a, "New radio messages:", "From: The Mercenaries")
}

func TestLiveAlertsEndWithTheLogin(t *testing.T) {
	s, st, term, a := alertSession(t)
	change(t, st, func(w *game.World) error { w.Players[2].ShipGeneration++; return nil })
	checkAlerts(t, s, term, a, "Your ship was destroyed. Reconnect for a replacement.")
	change(t, st, func(w *game.World) error { w.Players[2].Fighters = 0; return nil })
	checkAlerts(t, s, term, a)

	s, _, term, a = alertSession(t)
	a.season = 9 // the world moved on without this login
	checkAlerts(t, s, term, a, "A new season has begun")
	checkAlerts(t, s, term, a)
}

func TestAlertNewsOnlyAboutThisCaller(t *testing.T) {
	hit := func(id uint64, from, op, target string) game.NewsEvent {
		return game.NewsEvent{ID: id, Alias: from, Combat: &game.CombatNews{Operation: op, Target: target, Sector: 4, Amount: 1}}
	}
	w := &game.World{News: []game.NewsEvent{
		hit(1, "Old", "missile-ship", "Me"),
		hit(2, "Rival", "missile-ship", "Me"),
		hit(3, "Rival", "missile-ship", "Other"),
		hit(4, "Me", "plasma-ship", "Me"),
		hit(5, "Rival", "sector-destroyed", "Me"),
		hit(6, "Rival", "ship-death", "Me"),
		{ID: 7, Alias: "Me"},
	}}
	got := strings.Join(alertNews(w, 2, "Me"), "|")
	if got != "Rival missiles hit Me in sector 4: shields 1, fighters destroyed 0.|Rival destroyed 1 fighters belonging to Me in sector 4.|Rival killed Me!" {
		t.Fatal(got)
	}
}
