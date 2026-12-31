//go:build !windows

package core

func systemVault() Vault { return nil }
