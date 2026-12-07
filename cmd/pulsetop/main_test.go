package main

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestClampRefresh(t *testing.T) {
	cases := []struct {
		in   time.Duration
		want time.Duration
	}{
		{0, minRefresh},
		{-time.Second, minRefresh},
		{10 * time.Millisecond, minRefresh},
		{250 * time.Millisecond, minRefresh},
		{500 * time.Millisecond, 500 * time.Millisecond},
		{3 * time.Second, 3 * time.Second},
		{5 * time.Second, maxRefresh},
		{time.Minute, maxRefresh},
	}
	for _, c := range cases {
		if got := clampRefresh(c.in); got != c.want {
			t.Errorf("clampRefresh(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestProgramError(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		wantErr bool
	}{
		{"clean quit", nil, false},
		{"interrupted", fmt.Errorf("%w: %w", tea.ErrProgramKilled, tea.ErrInterrupted), false},
		{"context cancel", fmt.Errorf("%w: %w", tea.ErrProgramKilled, context.Canceled), false},
		{"plain cancel", context.Canceled, false},
		{"panic", fmt.Errorf("%w: %w", tea.ErrProgramKilled, tea.ErrProgramPanic), true},
		{"killed", tea.ErrProgramKilled, true},
		{"other", errors.New("renderer exploded"), true},
	}
	for _, c := range cases {
		got := programError(c.err)
		if c.wantErr {
			// The failure is reported as it came (the message is printed and the
			// process exits 1), so it stays identifiable.
			if got == nil {
				t.Errorf("%s: no error, want it reported", c.name)
			} else if !errors.Is(got, c.err) {
				t.Errorf("%s: reported %v, want the original error", c.name, got)
			}
			continue
		}
		if got != nil {
			t.Errorf("%s: got error %v, want a clean exit", c.name, got)
		}
	}
}
