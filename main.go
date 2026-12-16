package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/ponyo877/easy-matchmaking/entity"
	"github.com/ponyo877/easy-matchmaking/notify"
	"github.com/ponyo877/easy-matchmaking/ondemand"
	"golang.org/x/net/websocket"
)

var (
	port = flag.Int("port", 8000, "The server port (ignored when started by a systemd socket)")
	idle = flag.Duration("idle", time.Minute, "Exit after this long without connections when started by a systemd socket")
)

type ReqMsg struct {
	UserID    string    `json:"user_id"`
	CreatedAt time.Time `json:"created_at"`
}

type ResMsg struct {
	Type      string    `json:"type"`
	RoomID    string    `json:"room_id"`
	UserID    string    `json:"user_id"`
	CreatedAt time.Time `json:"created_at"`
}

func NewResMsg(roomID, userID string, createdAt time.Time) *ResMsg {
	return &ResMsg{"MATCH", roomID, userID, createdAt}
}

func match(p1, p2 *entity.User) {
	now := time.Now()
	roomID := entity.NewHash(now).String()
	writeMessage(p1.Conn(), NewResMsg(roomID, p2.ID(), now))
	writeMessage(p2.Conn(), NewResMsg(roomID, p1.ID(), now))
	log.Printf("Matched!: %s vs %s", p1.ID(), p2.ID())
}

func notifySlack(endpoint string) {
	if endpoint == "" {
		return
	}
	if err := notify.NewSlack(endpoint).Notify("<!here> Server started!"); err != nil {
		log.Println("Error notifying slack:", err.Error())
	}
}

func readMessages(ws *websocket.Conn, lobby *entity.Lobby[*entity.User]) {
	var mine *entity.User
	for {
		var req ReqMsg
		if err := websocket.JSON.Receive(ws, &req); err != nil {
			log.Printf("Receive failed: %s; closing connection...", err.Error())
			lobby.Leave(mine)
			return
		}
		// 同じ接続から続けて届いたときは、自分自身とマッチしないように前の登録と入れ替える
		lobby.Leave(mine)
		mine = entity.NewUser(ws, req.UserID, req.CreatedAt)
		log.Printf("New entry: %s", req.UserID)
		if opponent, ok := lobby.Join(mine); ok {
			match(opponent, mine)
		}
	}
}

func writeMessage(ws *websocket.Conn, res *ResMsg) {
	if err := websocket.JSON.Send(ws, res); err != nil {
		log.Println("Error sending message to client:", err.Error())
	}
}

func newHandler(endpoint string) http.Handler {
	lobby := &entity.Lobby[*entity.User]{}
	mux := http.NewServeMux()
	mux.Handle("/matchmaking", websocket.Server{Handler: func(ws *websocket.Conn) {
		// 通知が遅くても相手探しは待たせない。終了前に送り切るため、接続を閉じたあとに完了を待つ
		notified := make(chan struct{})
		go func() {
			defer close(notified)
			notifySlack(endpoint)
		}()
		readMessages(ws, lobby)
		ws.Close()
		<-notified
	}})
	return mux
}

func main() {
	flag.Parse()
	handler := newHandler(os.Getenv("SLACK_WEBHOOK_ENDPOINT"))
	if err := ondemand.Serve(fmt.Sprintf(":%d", *port), handler, *idle); err != nil {
		log.Fatal(err)
	}
}
