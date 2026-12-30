// whtest runs the engine without a window, for the automated tests.
// whtest DIR NAME UDPPORT TARGETPORT accept|always|decline|ask|hidden [send PEERNAME PATH...]
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"sync"
	"time"

	"wifihole/core"
)

func main() {
	a := os.Args
	port, _ := strconv.Atoi(a[3])
	target, _ := strconv.Atoi(a[4])
	mode := a[5]
	var e *core.Engine
	var once sync.Once
	end := make(chan string, 1)
	seen := make(chan core.Peer, 10)
	say := func(k string, v any) { b, _ := json.Marshal(v); fmt.Println(k, string(b)) }
	e, err := core.New(a[1]+"/conf", core.Events{
		Peers: func(p []core.Peer) {
			say("PEERS", p)
			for _, x := range p {
				if len(a) > 7 && x.Name == a[7] {
					once.Do(func() { seen <- x })
				}
			}
		},
		Transfer: func(t core.Transfer) {
			if t.State != "active" || t.Done == 0 {
				say("TRANSFER", t)
			}
			if t.Dir == "in" && t.State == "waiting" && mode != "ask" {
				go e.Answer(t.ID, mode != "decline", mode == "always")
			}
			if t.Dir == "out" && t.Finished() {
				end <- t.State
			}
		},
	})
	if err != nil {
		panic(err)
	}
	e.TestMode(port, []int{target})
	_ = e.SetFolder(a[1] + "/in")
	_ = e.SetName(a[2])
	_ = e.SetVisible(mode != "hidden")
	if err := e.Start(); err != nil {
		panic(err)
	}
	if len(a) > 6 && a[6] == "send" {
		select {
		case p := <-seen:
			if _, err := e.Send(p.ID, a[8:]); err != nil {
				fmt.Println("ERR", err)
				os.Exit(2)
			}
		case <-time.After(15 * time.Second):
			fmt.Println("ERR no peer")
			os.Exit(3)
		}
		s := <-end
		e.Close()
		if s != "done" {
			os.Exit(1)
		}
		return
	}
	select {}
}
