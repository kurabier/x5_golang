package order

import (
	"errors"
	"testing"
)

func TestIsValidID(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		id   string
		want bool
	}{
		{"UUID v4", "7c9e6679-7425-40de-944b-e07fc1f90ae7", true},
		{"верхний регистр", "7C9E6679-7425-40DE-944B-E07FC1F90AE7", true},
		{"не UUID", "nope", false},
		{"пустая строка", "", false},
		{"без дефисов", "7c9e6679742540de944be07fc1f90ae7", false},
		{"лишние символы вокруг", "x7c9e6679-7425-40de-944b-e07fc1f90ae7", false},
		{"не hex-символ", "7c9e6679-7425-40de-944b-e07fc1f90aeZ", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := IsValidID(tt.id); got != tt.want {
				t.Errorf("IsValidID(%q) = %v, want %v", tt.id, got, tt.want)
			}
		})
	}
}

func TestStatusValid(t *testing.T) {
	t.Parallel()
	tests := []struct {
		s    Status
		want bool
	}{
		{StatusNew, true}, {StatusProcessing, true},
		{StatusCompleted, true}, {StatusCancelled, true},
		{"shipped", false}, {"", false}, {"NEW", false},
	}
	for _, tt := range tests {
		t.Run(string(tt.s), func(t *testing.T) {
			t.Parallel()
			if got := tt.s.Valid(); got != tt.want {
				t.Errorf("Valid(%q) = %v, want %v", tt.s, got, tt.want)
			}
		})
	}
}

func TestOrderClone(t *testing.T) {
	t.Parallel()
	if (*Order)(nil).Clone() != nil {
		t.Error("Clone of nil must be nil")
	}
	src := &Order{
		ID:      "a",
		Items:   []Item{{Name: "Keyboard", Quantity: 1, Price: 100}},
		History: []StatusChange{{Status: StatusNew}},
	}
	c := src.Clone()
	c.Items[0].Name = "changed"
	c.History[0].Status = StatusCancelled
	if src.Items[0].Name != "Keyboard" || src.History[0].Status != StatusNew {
		t.Error("Clone must not share slices with the original")
	}
}

func TestValidationError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, field, msg, want string
	}{
		{"с полем", "items", "must not be empty", "items: must not be empty"},
		{"без поля", "", "bad input", "bad input"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := NewValidationError(tt.field, tt.msg)
			if err.Error() != tt.want {
				t.Errorf("Error() = %q, want %q", err.Error(), tt.want)
			}
			if !errors.Is(err, ErrValidation) {
				t.Error("errors.Is(err, ErrValidation) must be true")
			}
		})
	}
}
