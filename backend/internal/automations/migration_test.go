package automations

import (
	"os"
	"path/filepath"
	"testing"
)

func writeRecipe(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateLegacyAutomationsCopiesOnce(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "configs", "automations")
	target := filepath.Join(root, "data", "automations")
	writeRecipe(t, legacy, "dial.json", `{"id":"dial"}`)
	writeRecipe(t, legacy, "motion.json", `{"id":"motion"}`)
	writeRecipe(t, legacy, "notes.txt", "not a recipe")

	copied, err := MigrateLegacyAutomations(legacy, target)
	if err != nil {
		t.Fatal(err)
	}
	if copied != 2 {
		t.Fatalf("copied = %d, want 2 (only *.json recipes)", copied)
	}
	for name, want := range map[string]string{"dial.json": `{"id":"dial"}`, "motion.json": `{"id":"motion"}`} {
		data, err := os.ReadFile(filepath.Join(target, name))
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != want {
			t.Fatalf("%s = %q, want byte-identical %q", name, data, want)
		}
	}
	if _, err := os.Stat(filepath.Join(target, migrationMarkerName)); err != nil {
		t.Fatalf("migration marker missing: %v", err)
	}
	// Legacy files are retained (copy-not-move).
	if _, err := os.Stat(filepath.Join(legacy, "dial.json")); err != nil {
		t.Fatalf("legacy recipe removed by migration: %v", err)
	}

	// Second run is a no-op even with fresh legacy content.
	writeRecipe(t, legacy, "late.json", `{"id":"late"}`)
	copied, err = MigrateLegacyAutomations(legacy, target)
	if err != nil {
		t.Fatal(err)
	}
	if copied != 0 {
		t.Fatalf("second migration copied %d, want 0 (marker gates)", copied)
	}
	if _, err := os.Stat(filepath.Join(target, "late.json")); !os.IsNotExist(err) {
		t.Fatal("second migration must not copy new legacy files after the marker")
	}
}

func TestMigrateLegacyAutomationsSkipsWhenTargetHasRecipes(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "legacy")
	target := filepath.Join(root, "target")
	writeRecipe(t, legacy, "old.json", `{"id":"old"}`)
	writeRecipe(t, target, "new.json", `{"id":"new"}`)

	copied, err := MigrateLegacyAutomations(legacy, target)
	if err != nil {
		t.Fatal(err)
	}
	if copied != 0 {
		t.Fatalf("copied = %d, want 0 when target already authoritative", copied)
	}
	if _, err := os.Stat(filepath.Join(target, "old.json")); !os.IsNotExist(err) {
		t.Fatal("legacy recipe copied over an authoritative target")
	}
}

func TestMigrateLegacyAutomationsDeletedRecipesNeverResurrect(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "legacy")
	target := filepath.Join(root, "target")
	writeRecipe(t, legacy, "dial.json", `{"id":"dial"}`)

	if _, err := MigrateLegacyAutomations(legacy, target); err != nil {
		t.Fatal(err)
	}
	// User deletes every automation: target keeps only the marker.
	if err := os.Remove(filepath.Join(target, "dial.json")); err != nil {
		t.Fatal(err)
	}
	copied, err := MigrateLegacyAutomations(legacy, target)
	if err != nil {
		t.Fatal(err)
	}
	if copied != 0 {
		t.Fatalf("copied = %d after delete-all, want 0 (no resurrection)", copied)
	}
}

func TestMigrateLegacyAutomationsPartialFailureRollsBackAndRetries(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "legacy")
	target := filepath.Join(root, "target")
	writeRecipe(t, legacy, "a.json", `{"id":"a"}`)
	writeRecipe(t, legacy, "b.json", `{"id":"b"}`)
	// A directory where b.json must land makes the second copy fail
	// deterministically (rename onto a directory).
	if err := os.MkdirAll(filepath.Join(target, "b.json"), 0o750); err != nil {
		t.Fatal(err)
	}

	copied, err := MigrateLegacyAutomations(legacy, target)
	if err == nil {
		t.Fatal("expected mid-copy failure")
	}
	if copied != 0 {
		t.Fatalf("copied = %d on failure, want 0 (rolled back)", copied)
	}
	if _, statErr := os.Stat(filepath.Join(target, "a.json")); !os.IsNotExist(statErr) {
		t.Fatal("partially copied a.json must be rolled back so retry can happen")
	}
	if _, statErr := os.Stat(filepath.Join(target, migrationMarkerName)); !os.IsNotExist(statErr) {
		t.Fatal("marker must not exist after a failed migration")
	}

	// Remove the obstruction: the next run migrates everything.
	if err := os.RemoveAll(filepath.Join(target, "b.json")); err != nil {
		t.Fatal(err)
	}
	// The empty-but-for-obstruction target may still contain no json; retry.
	copied, err = MigrateLegacyAutomations(legacy, target)
	if err != nil {
		t.Fatal(err)
	}
	if copied != 2 {
		t.Fatalf("retry copied = %d, want 2", copied)
	}
}

func TestMigrateLegacyAutomationsResumesAfterCrash(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "legacy")
	target := filepath.Join(root, "target")
	writeRecipe(t, legacy, "a.json", `{"id":"a"}`)
	writeRecipe(t, legacy, "b.json", `{"id":"b"}`)
	// Simulate a crash mid-migration: sentinel present, one recipe copied,
	// no marker. The next boot must finish the copy, not mark the partial
	// target authoritative.
	writeRecipe(t, target, "a.json", `{"partial":true}`)
	if err := os.WriteFile(filepath.Join(target, migrationSentinelName), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	copied, err := MigrateLegacyAutomations(legacy, target)
	if err != nil {
		t.Fatal(err)
	}
	if copied != 2 {
		t.Fatalf("resumed migration copied %d, want 2", copied)
	}
	data, err := os.ReadFile(filepath.Join(target, "a.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"id":"a"}` {
		t.Fatalf("partial copy not overwritten: %q", data)
	}
	if _, err := os.Stat(filepath.Join(target, "b.json")); err != nil {
		t.Fatalf("remaining recipe not copied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, migrationMarkerName)); err != nil {
		t.Fatalf("marker missing after resume: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, migrationSentinelName)); !os.IsNotExist(err) {
		t.Fatal("sentinel left behind after successful resume")
	}
}

func TestMigrateLegacyAutomationsMarksAuthoritativeTarget(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "legacy")
	target := filepath.Join(root, "target")
	writeRecipe(t, legacy, "dial.json", `{"id":"dial"}`)
	writeRecipe(t, target, "existing.json", `{"id":"existing"}`)

	// A non-empty target is authoritative and must be marked, not copied
	// into — otherwise deleting every recipe later resurrects the legacy
	// ones (spec 106 AC-04, review H4).
	if copied, err := MigrateLegacyAutomations(legacy, target); err != nil || copied != 0 {
		t.Fatalf("migration over authoritative target = (%d, %v), want (0, nil)", copied, err)
	}
	if _, err := os.Stat(filepath.Join(target, migrationMarkerName)); err != nil {
		t.Fatalf("marker missing after authoritative target: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "dial.json")); !os.IsNotExist(err) {
		t.Fatal("legacy recipe copied over an authoritative target")
	}

	// Delete everything, including the marker? No: marker is retained, so
	// a rerun copies nothing.
	if err := os.Remove(filepath.Join(target, "existing.json")); err != nil {
		t.Fatal(err)
	}
	if copied, err := MigrateLegacyAutomations(legacy, target); err != nil || copied != 0 {
		t.Fatalf("rerun after deleting recipes = (%d, %v), want (0, nil)", copied, err)
	}
	if _, err := os.Stat(filepath.Join(target, "dial.json")); !os.IsNotExist(err) {
		t.Fatal("deleted automations were resurrected from legacy files")
	}
}

func TestMigrateLegacyAutomationsMissingLegacyIsNoop(t *testing.T) {
	root := t.TempDir()
	copied, err := MigrateLegacyAutomations(filepath.Join(root, "nope"), filepath.Join(root, "target"))
	if err != nil {
		t.Fatal(err)
	}
	if copied != 0 {
		t.Fatalf("copied = %d, want 0", copied)
	}
	if _, err := os.Stat(filepath.Join(root, "target", migrationMarkerName)); !os.IsNotExist(err) {
		t.Fatal("marker must not be written when there was nothing to migrate")
	}
}
