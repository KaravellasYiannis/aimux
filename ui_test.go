package main

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestInputKey(t *testing.T) {
	for _, tt := range []struct {
		key     tea.Key
		want    string
		literal bool
	}{
		{tea.Key{Code: 'x'}, "x", true},
		{tea.Key{Code: 'x', Mod: tea.ModShift, Text: "X"}, "X", true},
		{tea.Key{Code: 'x', Mod: tea.ModCtrl}, "", false},
		{tea.Key{Code: 'x', Mod: tea.ModAlt}, "", false},
		{tea.Key{Code: 'c', Mod: tea.ModCtrl}, "C-c", false},
	} {
		if got, literal := inputKey(tea.KeyPressMsg(tt.key)); got != tt.want || literal != tt.literal {
			t.Errorf("inputKey(%v) = %q, %t; want %q, %t", tt.key, got, literal, tt.want, tt.literal)
		}
	}
}
