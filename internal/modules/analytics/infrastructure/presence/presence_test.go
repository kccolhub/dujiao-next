package presence

import (
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestPresenceWindow(t *testing.T) {
	tracker := New(nil, "test")
	now := time.Now()
	tracker.Touch(t.Context(), "a", now)
	tracker.Touch(t.Context(), "b", now)
	tracker.Touch(t.Context(), "a", now.Add(time.Minute))
	tracker.Touch(t.Context(), "a", now)
	require.EqualValues(t, 2, tracker.Count(t.Context(), now.Add(299*time.Second)))
	require.EqualValues(t, 1, tracker.Count(t.Context(), now.Add(window)))
	require.EqualValues(t, 0, tracker.Count(t.Context(), now.Add(window+time.Minute)))
}
