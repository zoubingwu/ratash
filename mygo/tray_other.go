//go:build !darwin

package main

func speedIcon(icon []byte, up, down string) []byte { return icon }

func popupTray(show func()) { show() }
