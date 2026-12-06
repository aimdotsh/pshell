// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app/systemauth"
)

// serviceKeystore is an appLockSystem whose keys include the service, so the
// legacy and current names are told apart.
type serviceKeystore struct {
	items  map[[2]string][]byte
	prompt error
}

func (store *serviceKeystore) system() appLockSystem {
	return appLockSystem{
		method: func() systemauth.VerificationMethod { return systemauth.VerificationWindowsHello },
		verify: func(context.Context, string) error { return store.prompt },
		load: func(service, id string) ([]byte, error) {
			value, ok := store.items[[2]string{service, id}]
			if !ok {
				return nil, errors.New("not found")
			}
			return value, nil
		},
		store: func(service, id string, data []byte) error {
			store.items[[2]string{service, id}] = append([]byte(nil), data...)
			return nil
		},
		remove: func(service, id string) error {
			delete(store.items, [2]string{service, id})
			return nil
		},
	}
}

func (store *serviceKeystore) has(service, id string) bool {
	_, ok := store.items[[2]string{service, id}]
	return ok
}

func newServiceKeystore() *serviceKeystore {
	return &serviceKeystore{items: map[[2]string][]byte{}}
}

func TestAppLockReadsTheLegacyServiceName(t *testing.T) {
	store := newServiceKeystore()
	system := store.system()
	const id = "0123456789abcdef"
	if system.enabled(id) {
		t.Fatal("enabled before any marker was stored")
	}
	store.items[[2]string{keyService(legacyAppLockSystemService), id}] = []byte(appLockSystemMarker)
	if !system.enabled(id) {
		t.Fatal("a marker under the legacy service was not read")
	}
	if store.has(keyService(appLockSystemService), id) {
		t.Fatal("enabled() wrote under the current service")
	}
}

func TestAppLockEnrollmentWritesTheCurrentNameAndDropsTheLegacyOne(t *testing.T) {
	store := newServiceKeystore()
	system := store.system()
	record, err := newLockVerifier("long fixture password", "old-system-id")
	if err != nil {
		t.Fatal(err)
	}
	store.items[[2]string{keyService(legacyAppLockSystemService), record.SystemID}] = []byte(appLockSystemMarker)
	path := filepath.Join(t.TempDir(), "lock.json")
	updated, err := system.perform(context.Background(), record, path, appLockEnroll, "long fixture password", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if updated.SystemID == record.SystemID || updated.SystemID == "" {
		t.Fatalf("enroll kept system id %q", updated.SystemID)
	}
	if !store.has(keyService(appLockSystemService), updated.SystemID) {
		t.Fatal("the marker was not stored under the current service")
	}
	if store.has(keyService(legacyAppLockSystemService), updated.SystemID) {
		t.Fatal("a legacy marker was written")
	}
	if store.has(keyService(legacyAppLockSystemService), record.SystemID) || store.has(keyService(appLockSystemService), record.SystemID) {
		t.Fatal("the replaced marker was left behind")
	}
}

func TestAppLockRevokeRemovesBothServiceNames(t *testing.T) {
	store := newServiceKeystore()
	system := store.system()
	record, err := newLockVerifier("long fixture password", "0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	store.items[[2]string{keyService(appLockSystemService), record.SystemID}] = []byte(appLockSystemMarker)
	store.items[[2]string{keyService(legacyAppLockSystemService), record.SystemID}] = []byte(appLockSystemMarker)
	path := filepath.Join(t.TempDir(), "lock.json")
	if err := record.save(path); err != nil {
		t.Fatal(err)
	}
	if _, err := system.perform(context.Background(), record, path, appLockRevoke, "long fixture password", "", ""); err != nil {
		t.Fatal(err)
	}
	if store.has(keyService(appLockSystemService), record.SystemID) || store.has(keyService(legacyAppLockSystemService), record.SystemID) {
		t.Fatal("revoking left a marker under one of the names")
	}
}

func TestAppLockSystemUnlockMigratesTheLegacyMarker(t *testing.T) {
	store := newServiceKeystore()
	system := store.system()
	record, err := newLockVerifier("long fixture password", "0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	store.items[[2]string{keyService(legacyAppLockSystemService), record.SystemID}] = []byte(appLockSystemMarker)
	path := filepath.Join(t.TempDir(), "lock.json")
	if _, err := system.perform(context.Background(), record, path, appLockSystemUnlock, "", "", ""); err != nil {
		t.Fatal(err)
	}
	if !store.has(keyService(appLockSystemService), record.SystemID) {
		t.Fatal("the marker was not migrated to the current service")
	}
	if store.has(keyService(legacyAppLockSystemService), record.SystemID) {
		t.Fatal("the legacy marker was not removed after the migration")
	}
}

func TestAppLockSystemUnlockWithoutEitherMarkerIsUnavailable(t *testing.T) {
	store := newServiceKeystore()
	system := store.system()
	record, err := newLockVerifier("long fixture password", "0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "lock.json")
	if _, err := system.perform(context.Background(), record, path, appLockSystemUnlock, "", "", ""); !errors.Is(err, systemauth.ErrUnavailable) {
		t.Fatalf("no marker = %v", err)
	}
}
