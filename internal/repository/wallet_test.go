package repository_test

import (
	"testing"

	"github.com/platojobs/dramahub/internal/repository"
)

func TestCheckinReward(t *testing.T) {
	tests := []struct {
		streak int
		want   int
	}{
		{streak: 0, want: 0},
		{streak: 1, want: 10},
		{streak: 2, want: 15},
		{streak: 3, want: 20},
		{streak: 7, want: 40},
		{streak: 8, want: 45},
		{streak: 9, want: 50},
		{streak: 30, want: 50},
	}
	for _, tt := range tests {
		if got := repository.CheckinReward(tt.streak); got != tt.want {
			t.Errorf("CheckinReward(%d) = %d, want %d", tt.streak, got, tt.want)
		}
	}
}
