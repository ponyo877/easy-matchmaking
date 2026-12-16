package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

func dial(t *testing.T, srv *httptest.Server, userID string) *websocket.Conn {
	t.Helper()
	ws, err := websocket.Dial(strings.Replace(srv.URL, "http", "ws", 1)+"/matchmaking", "", "http://localhost")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.Close() })
	if err := websocket.JSON.Send(ws, ReqMsg{UserID: userID, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	return ws
}

func receive(ws *websocket.Conn, timeout time.Duration) (ResMsg, error) {
	var res ResMsg
	ws.SetReadDeadline(time.Now().Add(timeout))
	err := websocket.JSON.Receive(ws, &res)
	return res, err
}

func TestMatch(t *testing.T) {
	srv := httptest.NewServer(newHandler(""))
	defer srv.Close()

	// 待っているあいだに切断した人とはマッチしない
	gone := dial(t, srv, "gone")
	time.Sleep(50 * time.Millisecond)
	gone.Close()
	time.Sleep(50 * time.Millisecond)

	a := dial(t, srv, "a")
	if res, err := receive(a, 200*time.Millisecond); err == nil {
		t.Fatalf("matched without an opponent: %+v", res)
	}
	a.SetReadDeadline(time.Time{})
	b := dial(t, srv, "b")
	resA, errA := receive(a, time.Second)
	resB, errB := receive(b, time.Second)
	if errA != nil || errB != nil {
		t.Fatal(errA, errB)
	}
	if resA.Type != "MATCH" || resA.UserID != "b" || resB.UserID != "a" || resA.RoomID != resB.RoomID || len(resA.RoomID) != 7 {
		t.Fatalf("unexpected: %+v %+v", resA, resB)
	}
}

func TestSameConnectionDoesNotMatchItself(t *testing.T) {
	srv := httptest.NewServer(newHandler(""))
	defer srv.Close()
	a := dial(t, srv, "a")
	if err := websocket.JSON.Send(a, ReqMsg{UserID: "a"}); err != nil {
		t.Fatal(err)
	}
	if res, err := receive(a, 200*time.Millisecond); err == nil {
		t.Fatalf("matched with itself: %+v", res)
	}
}
