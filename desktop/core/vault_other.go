//go:build !windows && !darwin

package core

func systemVault(string) Vault { return nil }
