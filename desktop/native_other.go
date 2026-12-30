//go:build !windows && !darwin

package main

func explore(string, string) {}
func services(*App)          {}
func attention()             {}
func loginGet() bool         { return false }
func loginSet(bool) error    { return nil }
func menuSet(bool) error     { return nil }
