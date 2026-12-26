package synapseadmin

import (
	"encoding/json"
	"testing"
)

// SQLite-backed servers send some media flags as 0/1.
func TestMediaFlagsAsNumbers(t *testing.T) {
	var mi MediaInfo
	if err := json.Unmarshal([]byte(`{"media_id":"abc","media_length":5,"authenticated":1,"safe_from_quarantine":0}`), &mi); err != nil {
		t.Fatal(err)
	}
	if mi.MediaID != "abc" || mi.MediaLength != 5 || !mi.Authenticated || mi.SafeFromQuarantine {
		t.Errorf("got %+v", mi)
	}
	var um UserMedia
	if err := json.Unmarshal([]byte(`{"media_id":"x","safe_from_quarantine":1}`), &um); err != nil {
		t.Fatal(err)
	}
	if um.MediaID != "x" || !um.SafeFromQuarantine {
		t.Errorf("got %+v", um)
	}
	for in, want := range map[string]flexBool{"true": true, "false": false, "null": false, "1": true, "0": false} {
		var got flexBool
		if err := json.Unmarshal([]byte(in), &got); err != nil || got != want {
			t.Errorf("%s: got %v, %v", in, got, err)
		}
	}
	if err := json.Unmarshal([]byte(`"yes"`), new(flexBool)); err == nil {
		t.Error("want error for a string")
	}
}
