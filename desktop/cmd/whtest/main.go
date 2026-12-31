// whtest runs the engine without a window, for the automated tests. With both ports 0 it uses
// the real network, to test with a phone.
//
//	whtest DIR NAME UDPPORT TARGETPORT pair [PICK]        pair with whoever is looking; PICK starts it
//	whtest DIR NAME UDPPORT TARGETPORT run                receive until stopped
//	whtest DIR NAME UDPPORT TARGETPORT send PEER PATH...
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
	cmd := a[5]
	var e *core.Engine
	end := make(chan string, 10)
	online := make(chan string, 100)
	var once sync.Once
	stage := ""
	e, err := core.New(a[1]+"/conf", core.Events{
		Devices: func(l []core.Device) {
			for _, d := range l {
				fmt.Println("DEVICE", d.Name, d.OS, d.Online)
				if d.Online && len(a) > 6 && d.Name == a[6] {
					online <- d.ID
				}
			}
		},
		Pair: func(p core.PairState) {
			if p.Stage != stage {
				stage = p.Stage
				fmt.Println("PAIR", p.Stage, "code="+p.Code, p.Peer, p.Error)
				if stage == "code" {
					go e.PairConfirm(true)
				}
				if stage == "done" || stage == "error" {
					end <- stage
				}
			}
			if len(a) > 6 && cmd == "pair" {
				for _, f := range p.Found {
					if f.Name == a[6] {
						once.Do(func() { go e.PairPick(f.ID) })
					}
				}
			}
		},
		Transfer: func(t core.Transfer) {
			if b, _ := json.Marshal(t); t.State != "active" || t.Done == t.Resumed {
				fmt.Println("TRANSFER", string(b))
			}
			if t.Dir == "out" && t.Finished() {
				end <- t.State
			}
		},
	})
	if err != nil {
		panic(err)
	}
	if port != 0 {
		e.TestMode(port, []int{target})
	}
	_ = e.SetFolder(a[1] + "/in")
	_ = e.SetName(a[2])
	if err := e.Start(); err != nil {
		panic(err)
	}
	wait := func(c chan string, d time.Duration) string {
		select {
		case s := <-c:
			return s
		case <-time.After(d):
			fmt.Println("TIMEOUT")
			os.Exit(3)
		}
		return ""
	}
	switch cmd {
	case "pair":
		e.PairStart()
		s := wait(end, 90*time.Second)
		time.Sleep(2 * time.Second)
		e.Close()
		if s != "done" {
			os.Exit(1)
		}
	case "send":
		if _, err := e.Send(wait(online, 60*time.Second), a[7:]); err != nil {
			fmt.Println("ERR", err)
			os.Exit(2)
		}
		s := wait(end, 10*time.Minute)
		e.Close()
		if s != "done" {
			os.Exit(1)
		}
	default:
		select {}
	}
}
