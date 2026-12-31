// Package mobile is the Go engine as the Android app sees it. gomobile turns it into a
// library, so everything is passed as plain text, numbers and JSON.
package mobile

import (
	"encoding/json"

	"wifihole/core"
)

// Events is implemented by the Android app. Lists and states arrive as JSON.
type Events interface {
	Devices(json string)
	Transfer(json string)
	Pair(json string)
	Notice(text string)
}

// Phone is implemented by the Android app. See core.Phone.
type Phone interface {
	Free() int64
	Create(path string) (string, error)
	Open(token string, write bool) (int, error)
	Commit(token string) error
	Delete(token string)
	OpenSource(token string) (int, error)
	Bind(fd int)
	Networks() string
}

type Wifihole struct{ e *core.Engine }

func text(v any) string { b, _ := json.Marshal(v); return string(b) }

func NewWifihole(dir, name, kind string, p Phone, ev Events) (*Wifihole, error) {
	e, err := core.New(dir, core.Events{
		Devices:  func(d []core.Device) { ev.Devices(text(d)) },
		Transfer: func(t core.Transfer) { ev.Transfer(text(t)) },
		Pair:     func(p core.PairState) { ev.Pair(text(p)) },
		Notice:   ev.Notice,
	})
	if err != nil {
		return nil, err
	}
	e.UsePhone(p)
	e.DefaultName(name)
	e.SetKind(kind)
	return &Wifihole{e}, nil
}

func (w *Wifihole) Start() error            { return w.e.Start() }
func (w *Wifihole) Stop()                   { w.e.Close() }
func (w *Wifihole) NetworkChanged()         { w.e.NetworkChanged() }
func (w *Wifihole) Refresh()                { w.e.Refresh() }
func (w *Wifihole) Busy() bool              { return w.e.Busy() }
func (w *Wifihole) Name() string            { return w.e.Settings().Name }
func (w *Wifihole) SetName(n string) error  { return w.e.SetName(n) }
func (w *Wifihole) Devices() string         { return text(w.e.Devices()) }
func (w *Wifihole) Retry(id string) error   { return w.e.Retry(id) }
func (w *Wifihole) CanRetry(id string) bool { return w.e.CanRetry(id) }
func (w *Wifihole) Cancel(id string)        { w.e.Cancel(id) }
func (w *Wifihole) PairStart()              { w.e.PairStart() }
func (w *Wifihole) PairStop()               { w.e.PairStop() }
func (w *Wifihole) PairPick(id string)      { w.e.PairPick(id) }
func (w *Wifihole) PairConfirm(yes bool)    { w.e.PairConfirm(yes) }
func (w *Wifihole) Remove(id string) error  { return w.e.Remove(id) }
func (w *Wifihole) ForgetAll() error        { return w.e.Leave() }

// Send takes a JSON list of {token, name, size, time}.
func (w *Wifihole) Send(device, items string) error {
	var l []core.PhoneItem
	if err := json.Unmarshal([]byte(items), &l); err != nil {
		return err
	}
	_, err := w.e.SendPhone(device, l)
	return err
}
