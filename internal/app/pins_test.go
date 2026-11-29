package app

import (
	"context"
	"testing"
)

func TestPinSetSlotsAndCloseAll(t *testing.T) {
	var s pinSet
	a, ctxA := s.add(context.Background())
	b, ctxB := s.add(context.Background())
	if a != 0 || b != 1 {
		t.Fatalf("slots %d, %d", a, b)
	}
	s.remove(a)
	if ctxA.Err() == nil {
		t.Error("removed pin's context not cancelled")
	}
	if c, _ := s.add(context.Background()); c != 0 {
		t.Errorf("freed slot not reused: %d", c)
	}
	s.closeAll()
	if ctxB.Err() == nil || s.count() != 0 {
		t.Errorf("closeAll: ctx %v, %d open", ctxB.Err(), s.count())
	}
}
