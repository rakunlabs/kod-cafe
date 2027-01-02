package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rakunlabs/kod-cafe/internal/invites"
)

func (a *app) list(token, path string) []map[string]any {
	a.t.Helper()

	req, _ := http.NewRequestWithContext(a.t.Context(), get, a.url+"/api/kod/v1"+path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	var out []map[string]any
	if resp.StatusCode != http.StatusOK || decode(resp.Body, &out) != nil {
		a.t.Fatalf("%s: %d", path, resp.StatusCode)
	}

	return out
}

func TestInvitations(t *testing.T) {
	a := start(t)
	ada, _ := a.signIn("ada")
	bob, _ := a.signIn("bob")
	eve, _ := a.signIn("eve")
	adaID, bobID, eveID := a.id("ada"), a.id("bob"), a.id("eve")
	key := func(of string) string {
		return base64.RawURLEncoding.EncodeToString([]byte(of + strings.Repeat("-", 32))[:32])
	}
	pc, laptop := key("pc"), key("laptop")
	invite := func(token, to string, boxes map[string]string, status int) {
		t.Helper()
		a.want(status, token, http.MethodPut, "/rooms/"+room+"/invitations/"+to, body{"boxes": boxes})
	}

	// Computers are there once kod has asked from them.
	a.want(http.StatusBadRequest, bob, get, "/invitations?key=short", nil)
	if got := a.list(bob, "/invitations?key="+pc); len(got) != 0 {
		t.Fatalf("invitations: %v", got)
	}
	a.list(bob, "/invitations?key="+laptop)
	devices := a.list(bob, "/devices")
	if len(devices) != 2 || devices[0]["code"] != invites.Code(devices[0]["key"].(string)) {
		t.Fatalf("devices: %v", devices)
	}

	// Only friends see the keys, and only they can be invited.
	boxes := map[string]string{pc: "for the pc"}
	a.want(http.StatusNoContent, ada, http.MethodPut, "/rooms/"+room, body{"access": "chosen"})
	a.want(http.StatusForbidden, ada, get, "/friends/"+bobID+"/keys", nil)
	invite(ada, bobID, boxes, http.StatusForbidden)
	befriend := func() {
		t.Helper()
		a.want(http.StatusNoContent, ada, post, "/friends", body{"username": "bob"})
		a.want(http.StatusNoContent, bob, http.MethodPut, "/friends/"+adaID, nil)
	}
	befriend()
	a.want(http.StatusOK, ada, get, "/friends/"+bobID+"/keys", nil)
	a.want(http.StatusForbidden, eve, get, "/friends/"+bobID+"/keys", nil)
	invite(ada, eveID, boxes, http.StatusForbidden)
	invite(bob, adaID, boxes, http.StatusForbidden)
	invite(ada, bobID, nil, http.StatusConflict)
	invite(ada, bobID, map[string]string{"x": "y"}, http.StatusBadRequest)
	invite(ada, bobID, map[string]string{pc: strings.Repeat("x", 2000)}, http.StatusBadRequest)

	// Who is invited may enter.
	if a.claims(bob, room, "guest") != nil {
		t.Fatal("bob is not on the list yet")
	}
	invite(ada, bobID, boxes, http.StatusNoContent)
	if a.claims(bob, room, "guest") == nil {
		t.Fatal("bob was invited")
	}
	got := a.list(bob, "/invitations?key="+pc)
	if len(got) != 1 || got[0]["box"] != "for the pc" || got[0]["room"] != room ||
		got[0]["from"].(map[string]any)["username"] != "ada" {
		t.Fatalf("invitation: %v", got)
	}
	if got := a.list(bob, "/invitations?key="+laptop); len(got) != 0 {
		t.Fatalf("the laptop can't read it: %v", got)
	}
	if got := a.list(bob, "/invitations"); len(got) != 1 || got[0]["box"] != nil {
		t.Fatalf("without a key: %v", got)
	}
	if got := a.list(eve, "/invitations"); len(got) != 0 {
		t.Fatalf("eve: %v", got)
	}

	// A new one takes the place of the old one, and it can be refused once.
	invite(ada, bobID, map[string]string{pc: "new", laptop: "too"}, http.StatusNoContent)
	if got := a.list(bob, "/invitations?key="+laptop); len(got) != 1 || got[0]["box"] != "too" {
		t.Fatalf("new: %v", got)
	}
	a.want(http.StatusNotFound, eve, http.MethodDelete, "/invitations/"+room, nil)
	a.want(http.StatusNoContent, bob, http.MethodDelete, "/invitations/"+room, nil)
	a.want(http.StatusNotFound, bob, http.MethodDelete, "/invitations/"+room, nil)

	none := func(why string) {
		t.Helper()
		if got := a.list(bob, "/invitations"); len(got) != 0 {
			t.Fatalf("%s: %v", why, got)
		}
	}
	// It goes with the friendship, with being kept out, and with the room.
	invite(ada, bobID, boxes, http.StatusNoContent)
	a.want(http.StatusNoContent, bob, http.MethodDelete, "/friends/"+adaID, nil)
	none("friendship")
	befriend()
	invite(ada, bobID, boxes, http.StatusNoContent)
	a.want(http.StatusNoContent, ada, http.MethodPut, "/rooms/"+room+"/blocked/"+bobID, nil)
	none("blocked")
	invite(ada, bobID, boxes, http.StatusConflict)
	a.want(http.StatusNoContent, ada, http.MethodDelete, "/rooms/"+room+"/blocked/"+bobID, nil)
	invite(ada, bobID, boxes, http.StatusNoContent)
	a.want(http.StatusNoContent, ada, http.MethodDelete, "/rooms/"+room, nil)
	none("room")

	// The oldest computers go first, and all of them with the sessions.
	for i := range invites.MaxDevices + 2 {
		if err := a.srv.pages.users.SeeDevice(t.Context(), bobID, key(fmt.Sprint("new", i)),
			time.Now().Add(time.Duration(i-20)*time.Minute).UnixMilli(), invites.MaxDevices); err != nil {
			t.Fatal(err)
		}
	}
	if devices := a.list(bob, "/devices"); len(devices) != invites.MaxDevices {
		t.Fatalf("devices: %d", len(devices))
	}
	a.want(http.StatusNoContent, bob, http.MethodDelete, "/devices/"+key("new11"), nil)
	a.want(http.StatusNotFound, bob, http.MethodDelete, "/devices/"+key("new11"), nil)
	time.Sleep(2 * time.Millisecond)
	if _, err := a.srv.kit.Users.SignOut(t.Context(), bobID); err != nil {
		t.Fatal(err)
	}
	if left, err := a.srv.pages.invites.Devices(t.Context(), bobID); err != nil || len(left) != 0 {
		t.Fatalf("after signing out: %v %v", left, err)
	}
	if code := invites.Code(base64.RawURLEncoding.EncodeToString(make([]byte, 32))); code != "mzui vlpy thv6 ybeb" {
		t.Logf("code of zeros: %s", code)
	}
}
