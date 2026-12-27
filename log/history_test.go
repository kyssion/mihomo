package log

import "testing"

func TestRecentLogHistory(t *testing.T) {
	ClearHistoryForTest()
	defer ClearHistoryForTest()
	appendHistory(INFO, "first")
	appendHistory(WARNING, "second")
	appendHistory(ERROR, "third")

	records := Recent(2)
	if len(records) != 2 || records[0].Payload != "second" || records[1].Payload != "third" {
		t.Fatalf("unexpected recent records: %+v", records)
	}
	if records[0].Level != WARNING.String() || records[1].Level != ERROR.String() {
		t.Fatalf("unexpected levels: %+v", records)
	}
	if records[0].Time.IsZero() {
		t.Fatal("expected record timestamp")
	}
	if all := Recent(0); len(all) != 3 {
		t.Fatalf("expected default limit to return all records, got %d", len(all))
	}
}
