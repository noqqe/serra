package serra

import (
	"context"
	"errors"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// c1WithMigrations swaps schemaMigrations for the duration of the test.
func c1WithMigrations(t *testing.T, ms []schemaMigration) {
	t.Helper()
	orig := schemaMigrations
	schemaMigrations = ms
	t.Cleanup(func() { schemaMigrations = orig })
}

func c1InsertLegacyCard(t *testing.T, client StorageClient, id string) {
	t.Helper()
	_, err := client.getCardsCollection().InsertOne(context.TODO(), bson.M{"_id": id, legacyOwnershipField: 1})
	if err != nil {
		t.Fatal(err)
	}
}

func TestGetMetaCollection(t *testing.T) {
	client := testDB(t)
	coll := client.getMetaCollection()
	if coll.Name() != "meta" || coll.Database().Name() != databaseName {
		t.Errorf("meta collection = %s.%s, want %s.meta", coll.Database().Name(), coll.Name(), databaseName)
	}
}

func TestGetAndSetSchemaVersion(t *testing.T) {
	client := testDB(t)

	version, recorded, err := client.getSchemaVersion()
	if err != nil || version != 1 || recorded {
		t.Errorf("unrecorded = %d, %v, %v; want 1, false, nil", version, recorded, err)
	}

	for _, v := range []int{3, 2} {
		if err := client.setSchemaVersion(v); err != nil {
			t.Fatal(err)
		}
		version, recorded, err = client.getSchemaVersion()
		if err != nil || version != v || !recorded {
			t.Errorf("after set(%d) = %d, %v, %v", v, version, recorded, err)
		}
	}

	n, err := client.getMetaCollection().CountDocuments(context.TODO(), bson.M{})
	if err != nil || n != 1 {
		t.Errorf("meta holds %d documents (%v), want exactly 1", n, err)
	}
}

func TestGetSchemaVersionDecodeError(t *testing.T) {
	client := testDB(t)
	if _, err := client.getMetaCollection().InsertOne(context.TODO(), bson.M{"_id": schemaVersionDocID, "version": "not a number"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.getSchemaVersion(); err == nil {
		t.Error("expected decode error for a non-numeric version")
	}
}

func TestHasLegacyOwnershipData(t *testing.T) {
	client := testDB(t)

	if client.hasLegacyOwnershipData() {
		t.Error("empty database reported as legacy")
	}

	// Plain cached cards are not legacy.
	card := testCard("usg", "1")
	c1SeedCards(t, client.getCardsCollection(), card)
	if client.hasLegacyOwnershipData() {
		t.Error("pure Scryfall cards reported as legacy")
	}

	c1InsertLegacyCard(t, client, "legacy")
	if !client.hasLegacyOwnershipData() {
		t.Error("legacy card not detected")
	}

	// Once inventory has entries, the check is skipped entirely.
	c1Increment(t, client.getInventoryCollection(), card, FinishNonfoil, 1)
	if client.hasLegacyOwnershipData() {
		t.Error("check not skipped although inventory holds entries")
	}
}

func TestCheckSchemaVersionCurrentIsSilent(t *testing.T) {
	client := testDB(t)
	if err := client.setSchemaVersion(CurrentSchemaVersion); err != nil {
		t.Fatal(err)
	}
	stdout, stderr := captureOutput(t, client.CheckSchemaVersion)
	if stdout != "" || stderr != "" {
		t.Errorf("output = %q / %q, want none", stdout, stderr)
	}
}

func TestCheckSchemaVersionBehindWarns(t *testing.T) {
	client := testDB(t)
	if err := client.setSchemaVersion(CurrentSchemaVersion - 1); err != nil {
		t.Fatal(err)
	}
	_, stderr := captureOutput(t, client.CheckSchemaVersion)
	if !strings.Contains(stderr, "Database schema is out of date") || !strings.Contains(stderr, "serra migrate") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestCheckSchemaVersionAheadIsFatal(t *testing.T) {
	client := testDB(t)
	if err := client.setSchemaVersion(CurrentSchemaVersion + 1); err != nil {
		t.Fatal(err)
	}
	stderr := expectFatal(t, client.CheckSchemaVersion)
	if !strings.Contains(stderr, "Please upgrade serra") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestCheckSchemaVersionUnreadableWarns(t *testing.T) {
	client := testDB(t)
	if _, err := client.getMetaCollection().InsertOne(context.TODO(), bson.M{"_id": schemaVersionDocID, "version": "x"}); err != nil {
		t.Fatal(err)
	}
	_, stderr := captureOutput(t, client.CheckSchemaVersion)
	if !strings.Contains(stderr, "Could not determine database schema version") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestCheckSchemaVersionLegacyWarns(t *testing.T) {
	client := testDB(t)
	c1InsertLegacyCard(t, client, "legacy")

	_, stderr := captureOutput(t, client.CheckSchemaVersion)
	if !strings.Contains(stderr, "pre-5.0 format") {
		t.Errorf("stderr = %q, want legacy warning", stderr)
	}

	// The migrate command suppresses the hint.
	skipLegacyCheck = true
	t.Cleanup(func() { skipLegacyCheck = false })
	_, stderr = captureOutput(t, client.CheckSchemaVersion)
	if stderr != "" {
		t.Errorf("stderr with skipLegacyCheck = %q, want none", stderr)
	}
}

func TestApplySchemaMigrationsRecordsUnrecordedBaseline(t *testing.T) {
	client := testDB(t)
	stdout, _ := captureOutput(t, func() {
		if err := client.ApplySchemaMigrations(); err != nil {
			t.Errorf("ApplySchemaMigrations = %v", err)
		}
	})
	if !strings.Contains(stdout, "now recorded") {
		t.Errorf("stdout = %q", stdout)
	}
	version, recorded, err := client.getSchemaVersion()
	if err != nil || version != CurrentSchemaVersion || !recorded {
		t.Errorf("after apply = %d, %v, %v", version, recorded, err)
	}

	// Second run: already current.
	stdout, _ = captureOutput(t, func() {
		if err := client.ApplySchemaMigrations(); err != nil {
			t.Errorf("second ApplySchemaMigrations = %v", err)
		}
	})
	if !strings.Contains(stdout, "already at the latest version") {
		t.Errorf("second stdout = %q", stdout)
	}
}

func TestApplySchemaMigrationsAheadIsFatal(t *testing.T) {
	client := testDB(t)
	if err := client.setSchemaVersion(CurrentSchemaVersion + 1); err != nil {
		t.Fatal(err)
	}
	stderr := expectFatal(t, func() { client.ApplySchemaMigrations() })
	if !strings.Contains(stderr, "Please upgrade serra") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestApplySchemaMigrationsRunsPendingInOrder(t *testing.T) {
	client := testDB(t)
	if err := client.setSchemaVersion(CurrentSchemaVersion - 1); err != nil {
		t.Fatal(err)
	}

	var ran []int
	c1WithMigrations(t, []schemaMigration{
		{Version: CurrentSchemaVersion - 1, Description: "already applied", Up: func(StorageClient) error {
			ran = append(ran, CurrentSchemaVersion-1)
			return nil
		}},
		{Version: CurrentSchemaVersion, Description: "pending step", Up: func(c StorageClient) error {
			ran = append(ran, CurrentSchemaVersion)
			// The version is recorded only after Up returns.
			if v, _, _ := c.getSchemaVersion(); v != CurrentSchemaVersion-1 {
				t.Errorf("version during Up = %d, want %d", v, CurrentSchemaVersion-1)
			}
			return nil
		}},
	})

	stdout, _ := captureOutput(t, func() {
		if err := client.ApplySchemaMigrations(); err != nil {
			t.Errorf("ApplySchemaMigrations = %v", err)
		}
	})
	if len(ran) != 1 || ran[0] != CurrentSchemaVersion {
		t.Errorf("ran migrations %v, want only %d", ran, CurrentSchemaVersion)
	}
	if !strings.Contains(stdout, "pending step") || !strings.Contains(stdout, "now at version") {
		t.Errorf("stdout = %q", stdout)
	}
	if v, recorded, _ := client.getSchemaVersion(); v != CurrentSchemaVersion || !recorded {
		t.Errorf("final version = %d (recorded %v)", v, recorded)
	}
}

func TestApplySchemaMigrationsStopsOnFailure(t *testing.T) {
	client := testDB(t)
	if err := client.setSchemaVersion(CurrentSchemaVersion - 1); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	c1WithMigrations(t, []schemaMigration{
		{Version: CurrentSchemaVersion, Description: "fails", Up: func(StorageClient) error { return boom }},
	})

	var err error
	captureOutput(t, func() { err = client.ApplySchemaMigrations() })
	if !errors.Is(err, boom) {
		t.Errorf("err = %v, want wrapped boom", err)
	}
	if v, _, _ := client.getSchemaVersion(); v != CurrentSchemaVersion-1 {
		t.Errorf("version after failed migration = %d, want unchanged %d", v, CurrentSchemaVersion-1)
	}
}
