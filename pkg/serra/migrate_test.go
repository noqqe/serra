package serra

import (
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestToDateTime(t *testing.T) {
	dt := bson.NewDateTimeFromTime(fixedTime)
	if got := toDateTime(dt); got != dt {
		t.Errorf("toDateTime(DateTime) = %v, want %v", got, dt)
	}

	for _, v := range []any{nil, "2024-01-01", int64(12345), fixedTime} {
		before := time.Now().Add(-time.Second)
		got := toDateTime(v).Time()
		after := time.Now().Add(time.Second)
		if got.Before(before) || got.After(after) {
			t.Errorf("toDateTime(%#v) = %v, want now", v, got)
		}
	}
}
