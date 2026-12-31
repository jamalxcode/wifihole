//go:build !windows && !darwin

package main

func explore(string, string) {}
func services(*App)          {}
func attention()             {}
func stayAwake(bool)         {}
func loginGet() bool         { return false }
func loginSet(bool) error    { return nil }
func menuSet(bool) error     { return nil }
func chime()                 {}
func openFile(string) error  { return nil }
func clipFiles() []string    { return nil }
func clipPicture() []byte    { return nil }
func deviceKind() string     { return "" }
func systemLang() string     { return "en" }
func system() string         { return "" }
func install(string) error   { return errPlace }
func onlyHere(string)        {}
func prove(string) proof     { return proofImpossible }
