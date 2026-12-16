// Package ondemand は、systemd の socket activation で起動し、使われなくなったら終了する HTTP サーバを動かす。
package ondemand

import (
	"context"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"
)

// Serve は handler を動かす。
// systemd からソケットを渡されたときは、接続が idle のあいだ 1 本もなければ nil を返す。次の接続で systemd が起動し直す。
// 手で起動したときは addr で待ち受け、自分からは終了しない。
func Serve(addr string, handler http.Handler, idle time.Duration) error {
	l, activated, err := listen(addr)
	if err != nil {
		return err
	}
	t := &tracker{conns: map[net.Conn]struct{}{}, changed: make(chan struct{}, 1)}
	srv := &http.Server{
		ReadHeaderTimeout: 10 * time.Second,
		ConnState:         t.connState,
		// WebSocket の接続は http.Server の管理を離れるので、ハンドラの実行中も使用中として数える
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.add(1)
			defer t.add(-1)
			handler.ServeHTTP(w, r)
		}),
	}
	if !activated {
		return srv.Serve(l)
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(l) }()
	if err := t.waitIdle(idle, done); err != nil {
		return err
	}
	// 待ち受けをやめる直前に受けた接続は、最後まで処理してから終わる
	if err := srv.Shutdown(context.Background()); err != nil {
		return err
	}
	return t.waitIdle(0, nil)
}

func listen(addr string) (l net.Listener, activated bool, err error) {
	if os.Getenv("LISTEN_PID") != strconv.Itoa(os.Getpid()) || os.Getenv("LISTEN_FDS") != "1" {
		l, err = net.Listen("tcp", addr)
		return l, false, err
	}
	f := os.NewFile(3, "systemd-socket")
	defer f.Close()
	l, err = net.FileListener(f)
	return l, true, err
}

type tracker struct {
	mu       sync.Mutex
	conns    map[net.Conn]struct{}
	handlers int
	changed  chan struct{}
}

func (t *tracker) connState(c net.Conn, s http.ConnState) {
	t.mu.Lock()
	switch s {
	case http.StateNew:
		t.conns[c] = struct{}{}
	case http.StateClosed, http.StateHijacked:
		delete(t.conns, c)
	}
	t.mu.Unlock()
	t.notify()
}

func (t *tracker) add(n int) {
	t.mu.Lock()
	t.handlers += n
	t.mu.Unlock()
	t.notify()
}

func (t *tracker) notify() {
	select {
	case t.changed <- struct{}{}:
	default:
	}
}

func (t *tracker) busy() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.conns) > 0 || t.handlers > 0
}

// waitIdle は、使用中でない状態が d だけ続くまで待つ。先に done が来たらその値を返す
func (t *tracker) waitIdle(d time.Duration, done <-chan error) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	for {
		select {
		case err := <-done:
			return err
		case <-t.changed:
			timer.Reset(d)
		case <-timer.C:
			if !t.busy() {
				return nil
			}
		}
	}
}
