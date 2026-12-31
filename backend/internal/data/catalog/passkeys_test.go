package catalog_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aenimalabs/kodama/internal/data/catalog"
)

func TestListenerPasskeyLifecycle(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := catalog.Presence{ID: uuid.NewString(), Slug: "pk-" + uuid.NewString()[:8], DisplayName: "Aino"}
	if err := s.InsertPresence(ctx, p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.DeletePresence(ctx, p.ID) })

	if _, err := s.CreateListener(ctx, p.ID, "  ", "", "op"); err == nil {
		t.Fatal("blank listener name accepted")
	}
	anton, err := s.CreateListener(ctx, p.ID, "Anton Chernov", "Kodama representative", "op@kodama.house")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateListenerInvite(ctx, p.ID, "donor", anton.ID, "op", time.Hour); err == nil {
		t.Fatal("donor invite naming a listener accepted")
	}
	inv, err := s.CreateListenerInvite(ctx, p.ID, "listener", anton.ID, "op", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := s.PendingInvite(ctx, inv.Code)
	if err != nil || pending.ListenerID != anton.ID {
		t.Fatalf("pending invite: %v %+v", err, pending)
	}

	stale, err := s.CreateListenerInvite(ctx, p.ID, "listener", anton.ID, "op", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.RevokeInvite(ctx, stale.ID); err != nil || got.Status != catalog.InviteRevoked || got.ListenerID != anton.ID {
		t.Fatalf("revoke invite: %v %+v", err, got)
	}
	if _, err := s.PendingInvite(ctx, stale.Code); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("revoked invite still pending: %v", err)
	}
	if _, err := s.RevokeInvite(ctx, stale.ID); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("invite revoked twice: %v", err)
	}

	id, err := s.SaveCeremony(ctx, catalog.Ceremony{Kind: catalog.CeremonyRegister, Session: []byte(`{"challenge":"x"}`), InviteID: inv.ID, UserHandle: []byte("handle")}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.TakeCeremony(ctx, id, catalog.CeremonyLogin); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("wrong kind taken: %v", err)
	}
	c, err := s.TakeCeremony(ctx, id, catalog.CeremonyRegister)
	if err != nil || c.InviteID != inv.ID || string(c.UserHandle) != "handle" {
		t.Fatalf("take ceremony: %v %+v", err, c)
	}
	if _, err := s.TakeCeremony(ctx, id, catalog.CeremonyRegister); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("ceremony taken twice: %v", err)
	}

	credID := []byte(uuid.NewString())
	enrolled, err := s.CompleteRegistration(ctx, inv.ID, []byte("handle"), credID, []byte(`{"id":"x"}`), "Anton Chernov · Aino")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompleteRegistration(ctx, inv.ID, []byte("handle"), []byte("other"), []byte(`{}`), "again"); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("invite enrolled twice: %v", err)
	}
	tok, err := s.LookupDeviceToken(ctx, enrolled.Token)
	if err != nil || tok.ListenerID != anton.ID || tok.Role != "listener" || tok.PresenceID != p.ID {
		t.Fatalf("enrolled token: %v %+v", err, tok)
	}

	sp, err := s.ActivePasskey(ctx, credID)
	if err != nil || sp.ID != enrolled.Passkey.ID || string(sp.UserHandle) != "handle" {
		t.Fatalf("active passkey: %v %+v", err, sp)
	}
	login, err := s.CompleteLogin(ctx, sp.ID, []byte(`{"id":"x","authenticator":{"signCount":2}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetPasskey(ctx, sp.ID); got.LastUsedAt == nil {
		t.Fatal("last_used_at not stamped")
	}

	keys, err := s.ListPasskeys(ctx, p.ID)
	if err != nil || len(keys) != 1 {
		t.Fatalf("list passkeys: %v %+v", err, keys)
	}
	leftover, err := s.CreateListenerInvite(ctx, p.ID, "listener", anton.ID, "op", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeListener(ctx, anton.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PendingInvite(ctx, leftover.Code); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("revoked listener's open link still enrolls: %v", err)
	}
	if _, err := s.ActivePasskey(ctx, credID); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("revoked listener's passkey still active: %v", err)
	}
	if _, err := s.LookupDeviceToken(ctx, login); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("revoked listener's token still valid: %v", err)
	}
	if _, err := s.CreateListenerInvite(ctx, p.ID, "listener", anton.ID, "op", time.Hour); err == nil {
		t.Fatal("invite for a revoked listener accepted")
	}
}

func TestRevokePasskeyRevokesItsTokens(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := catalog.Presence{ID: uuid.NewString(), Slug: "pkr-" + uuid.NewString()[:8], DisplayName: "Tapio"}
	if err := s.InsertPresence(ctx, p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.DeletePresence(ctx, p.ID) })
	inv, err := s.CreateInvite(ctx, p.ID, "donor", "op", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	enrolled, err := s.CompleteRegistration(ctx, inv.ID, []byte("h"), []byte(uuid.NewString()), []byte(`{}`), "Tapio")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetPresence(ctx, p.ID); got.Status != catalog.StatusActive {
		t.Fatalf("donor enrollment should activate the presence, got %s", got.Status)
	}
	if err := s.RevokePasskey(ctx, enrolled.Passkey.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LookupDeviceToken(ctx, enrolled.Token); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("token of a revoked passkey still valid: %v", err)
	}
	if err := s.RevokePasskey(ctx, enrolled.Passkey.ID); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("second revoke: %v", err)
	}
}

func TestPasskeyAdminReachesItsTokens(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := catalog.Presence{ID: uuid.NewString(), Slug: "pka-" + uuid.NewString()[:8], DisplayName: "Aino"}
	if err := s.InsertPresence(ctx, p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.DeletePresence(ctx, p.ID) })
	inv, err := s.CreateInvite(ctx, p.ID, "listener", "op", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	enrolled, err := s.CompleteRegistration(ctx, inv.ID, []byte("h"), []byte(uuid.NewString()), []byte(`{}`), "Listener · Aino")
	if err != nil {
		t.Fatal(err)
	}
	if enrolled.Passkey.Admin {
		t.Fatal("a new passkey should not be admin")
	}
	if tok, err := s.LookupDeviceToken(ctx, enrolled.Token); err != nil || tok.Admin {
		t.Fatalf("token before admin: %v %+v", err, tok)
	}
	pk, err := s.SetPasskeyAdmin(ctx, enrolled.Passkey.ID, true)
	if err != nil || !pk.Admin {
		t.Fatalf("set admin: %v %+v", err, pk)
	}
	if tok, err := s.LookupDeviceToken(ctx, enrolled.Token); err != nil || !tok.Admin {
		t.Fatalf("existing token should turn admin: %v %+v", err, tok)
	}
	if list, err := s.ListPasskeys(ctx, p.ID); err != nil || len(list) != 1 || !list[0].Admin {
		t.Fatalf("list after admin: %v %+v", err, list)
	}
	if pk, err := s.SetPasskeyAdmin(ctx, enrolled.Passkey.ID, false); err != nil || pk.Admin {
		t.Fatalf("clear admin: %v %+v", err, pk)
	}
	if tok, err := s.LookupDeviceToken(ctx, enrolled.Token); err != nil || tok.Admin {
		t.Fatalf("token after clearing admin: %v %+v", err, tok)
	}
	if err := s.RevokePasskey(ctx, enrolled.Passkey.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetPasskeyAdmin(ctx, enrolled.Passkey.ID, true); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("admin on a revoked passkey: %v", err)
	}
}

func TestCloneDeviceTokenKeepsScopeAndEndsWithThePasskey(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	p := catalog.Presence{ID: uuid.NewString(), Slug: "clone-" + uuid.NewString()[:8], DisplayName: "Clone"}
	if err := s.InsertPresence(ctx, p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.DeletePresence(ctx, p.ID) })
	inv, err := s.CreateInvite(ctx, p.ID, "donor", "test", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	enrolled, err := s.CompleteRegistration(ctx, inv.ID, []byte("h"), []byte(uuid.NewString()), []byte(`{}`), "Phone")
	if err != nil {
		t.Fatal(err)
	}
	browser := uuid.NewString()
	if err := s.CloneDeviceToken(ctx, enrolled.Token, browser); err != nil {
		t.Fatal(err)
	}
	got, err := s.LookupDeviceToken(ctx, browser)
	if err != nil || got.Role != "donor" || got.PresenceID != p.ID {
		t.Fatalf("clone = %+v, %v", got, err)
	}
	if err := s.RevokePasskey(ctx, enrolled.Passkey.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LookupDeviceToken(ctx, browser); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("clone after revoke: %v", err)
	}
	if err := s.CloneDeviceToken(ctx, enrolled.Token, uuid.NewString()); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("clone of a revoked token: %v", err)
	}
}
