package services

import (
	"bytes"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

func TestFindTrashFolderPrefersSpecialUse(t *testing.T) {
	folders := []FolderInfo{
		{Name: "INBOX", Delim: "/"},
		{Name: "Archive/Deleted", Delim: "/"},
		{Name: "[Gmail]/Trash", Delim: "/", Attrs: []string{string(imap.MailboxAttrTrash)}},
	}

	got, ok := findTrashFolder(folders)
	if !ok {
		t.Fatal("expected a Trash folder")
	}
	if got.Name != "[Gmail]/Trash" {
		t.Errorf("got %q, want the \\Trash mailbox", got.Name)
	}
}

func TestFindTrashFolderFallsBackToLocalizedLeafName(t *testing.T) {
	folders := []FolderInfo{
		{Name: "INBOX", Delim: "/"},
		{Name: "Archive/已删除邮件", Delim: "/"},
		{Name: "Junk", Delim: "/", Attrs: []string{string(imap.MailboxAttrJunk)}},
	}

	got, ok := findTrashFolder(folders)
	if !ok {
		t.Fatal("expected a Trash folder")
	}
	if got.Name != "Archive/已删除邮件" {
		t.Errorf("got %q, want the localized Trash leaf", got.Name)
	}
}

func TestFindTrashFolderIgnoresJunkAndNonSelectableMatches(t *testing.T) {
	folders := []FolderInfo{
		{Name: "Deleted", Delim: "/", Attrs: []string{string(imap.MailboxAttrNoSelect)}},
		{Name: "Spam Trash", Delim: "/", Attrs: []string{string(imap.MailboxAttrJunk)}},
		{Name: "Archive", Delim: "/"},
	}

	if got, ok := findTrashFolder(folders); ok {
		t.Errorf("unexpected Trash candidate %+v", got)
	}
}

func TestDeleteEmailClearsCacheAndUpdatesFolderTotal(t *testing.T) {
	// Keep the test away from the real application cache.
	t.Setenv("HOME", t.TempDir())

	db := NewDBManager()
	if err := db.SaveEmails("acct", "INBOX", []EmailSummary{
		{UID: 1, Subject: "keep"},
		{UID: 2, Subject: "delete"},
	}); err != nil {
		t.Fatalf("SaveEmails: %v", err)
	}
	if err := db.SaveEmailBody("acct", "INBOX", &EmailDetail{
		UID: 2, Subject: "delete", BodyText: "body",
	}); err != nil {
		t.Fatalf("SaveEmailBody: %v", err)
	}
	if err := db.SaveFolderMeta("acct", "INBOX", FolderMeta{Total: 2, UIDNext: 3}); err != nil {
		t.Fatalf("SaveFolderMeta: %v", err)
	}

	if err := db.DeleteEmail("acct", "INBOX", 2); err != nil {
		t.Fatalf("DeleteEmail: %v", err)
	}

	emails, err := db.LoadEmails("acct", "INBOX")
	if err != nil {
		t.Fatalf("LoadEmails: %v", err)
	}
	if len(emails) != 1 || emails[0].UID != 1 {
		t.Errorf("remaining emails = %+v, want only uid 1", emails)
	}
	if _, err := db.LoadEmailBody("acct", "INBOX", 2); err == nil {
		t.Error("deleted message body survived")
	}
	meta, err := db.LoadFolderMeta("acct", "INBOX")
	if err != nil {
		t.Fatalf("LoadFolderMeta: %v", err)
	}
	if meta.Total != 1 {
		t.Errorf("folder total = %d, want 1", meta.Total)
	}
	if meta.UIDNext != 3 {
		t.Errorf("UIDNext = %d, want it unchanged at 3", meta.UIDNext)
	}
}

func TestDeleteEmailTreatsMissingServerUIDAsStaleCache(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	_, account := startTestIMAP(t, func(user *imapmemserver.User) {
		if err := user.Create("INBOX", nil); err != nil {
			t.Fatalf("Create(INBOX): %v", err)
		}
		if err := user.Create("Trash", nil); err != nil {
			t.Fatalf("Create(Trash): %v", err)
		}
	})

	db := NewDBManager()
	if err := db.SaveEmails(account.ID, "INBOX", []EmailSummary{{UID: 99, Subject: "already moved"}}); err != nil {
		t.Fatalf("SaveEmails: %v", err)
	}
	if err := db.SaveFolderMeta(account.ID, "INBOX", FolderMeta{Total: 1, UIDNext: 100}); err != nil {
		t.Fatalf("SaveFolderMeta: %v", err)
	}

	service := NewEmailService()
	if err := service.DeleteEmail(account, "INBOX", 99); err != nil {
		t.Fatalf("DeleteEmail: %v", err)
	}

	emails, err := db.LoadEmails(account.ID, "INBOX")
	if err != nil {
		t.Fatalf("LoadEmails: %v", err)
	}
	if len(emails) != 0 {
		t.Errorf("remaining emails = %+v, want the stale row removed", emails)
	}
	meta, err := db.LoadFolderMeta(account.ID, "INBOX")
	if err != nil {
		t.Fatalf("LoadFolderMeta: %v", err)
	}
	if meta.Total != 1 {
		t.Errorf("folder total = %d, want it unchanged because the server was already current", meta.Total)
	}
}

func TestRefreshEmailsPrunesMessagesDeletedElsewhere(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	_, account := startTestIMAP(t, func(user *imapmemserver.User) {
		if err := user.Create("INBOX", nil); err != nil {
			t.Fatalf("Create(INBOX): %v", err)
		}
		message := []byte("From: sender@example.com\r\nTo: user@example.com\r\nSubject: still here\r\n\r\nbody")
		if _, err := user.Append("INBOX", bytes.NewReader(message), &imap.AppendOptions{}); err != nil {
			t.Fatalf("Append(INBOX): %v", err)
		}
	})

	db := NewDBManager()
	if err := db.SaveEmails(account.ID, "INBOX", []EmailSummary{{UID: 99, Subject: "deleted elsewhere"}}); err != nil {
		t.Fatalf("SaveEmails: %v", err)
	}
	if err := db.SaveEmailBody(account.ID, "INBOX", &EmailDetail{
		UID: 99, Subject: "deleted elsewhere", BodyText: "stale body",
	}); err != nil {
		t.Fatalf("SaveEmailBody: %v", err)
	}

	service := NewEmailService()
	resp, err := service.RefreshEmails(account, "INBOX", 1, 20)
	if err != nil {
		t.Fatalf("RefreshEmails: %v", err)
	}
	if len(resp.Emails) != 1 || resp.Emails[0].Subject != "still here" {
		t.Errorf("refresh returned %+v, want only the server message", resp.Emails)
	}

	emails, err := db.LoadEmails(account.ID, "INBOX")
	if err != nil {
		t.Fatalf("LoadEmails: %v", err)
	}
	if len(emails) != 1 || emails[0].Subject != "still here" {
		t.Errorf("cached emails = %+v, want the stale row pruned", emails)
	}
	if _, err := db.LoadEmailBody(account.ID, "INBOX", 99); err == nil {
		t.Error("stale cached body survived the refresh")
	}
}

// A provider can stop exposing older mail through IMAP (Foxmail/QQ) without the
// message being deleted. The refresh reconciliation must keep such rows: their
// bodies are still readable offline and pruning them would destroy the archive.
func TestRefreshKeepsCachedMailOlderThanServerWindow(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	_, account := startTestIMAP(t, func(user *imapmemserver.User) {
		if err := user.Create("INBOX", nil); err != nil {
			t.Fatalf("Create(INBOX): %v", err)
		}
		for _, subject := range []string{"first", "second", "third"} {
			message := []byte("From: sender@example.com\r\nTo: user@example.com\r\nSubject: " + subject + "\r\n\r\nbody")
			if _, err := user.Append("INBOX", bytes.NewReader(message), &imap.AppendOptions{}); err != nil {
				t.Fatalf("Append(%s): %v", subject, err)
			}
		}
	})

	db := NewDBManager()
	if err := db.SaveEmails(account.ID, "INBOX", []EmailSummary{{
		UID: 1, Subject: "cached archive", Date: "2026-01-01T00:00:00Z",
	}}); err != nil {
		t.Fatalf("SaveEmails: %v", err)
	}
	if err := db.SaveEmailBody(account.ID, "INBOX", &EmailDetail{
		UID: 1, Subject: "cached archive", BodyText: "still readable offline",
	}); err != nil {
		t.Fatalf("SaveEmailBody: %v", err)
	}

	// Delete the two oldest messages on the server. UID 3 is now the oldest UID
	// the mailbox exposes, while UID 1 remains in the local cache.
	client, err := connectIMAP(account, 10*time.Second)
	if err != nil {
		t.Fatalf("connectIMAP: %v", err)
	}
	if _, err := selectMailbox(client, "INBOX", false); err != nil {
		t.Fatalf("selectMailbox: %v", err)
	}
	var deleted imap.UIDSet
	deleted.AddRange(1, 2)
	if err := client.Store(deleted, &imap.StoreFlags{
		Op:     imap.StoreFlagsAdd,
		Silent: true,
		Flags:  []imap.Flag{imap.FlagDeleted},
	}, nil).Close(); err != nil {
		t.Fatalf("Store(\\Deleted): %v", err)
	}
	if err := client.Expunge().Close(); err != nil {
		t.Fatalf("Expunge: %v", err)
	}
	client.Logout()

	service := NewEmailService()
	resp, err := service.RefreshEmails(account, "INBOX", 1, 20)
	if err != nil {
		t.Fatalf("RefreshEmails: %v", err)
	}
	if len(resp.Emails) != 2 {
		t.Fatalf("refresh returned %d rows, want the server message plus the cached archive", len(resp.Emails))
	}

	emails, err := db.LoadEmails(account.ID, "INBOX")
	if err != nil {
		t.Fatalf("LoadEmails: %v", err)
	}
	byUID := make(map[uint32]EmailSummary, len(emails))
	for _, email := range emails {
		byUID[email.UID] = email
	}
	if _, ok := byUID[1]; !ok {
		t.Error("cached message older than the server's visible window was pruned")
	}
	if _, ok := byUID[3]; !ok {
		t.Error("the message the server still exposes is missing from the cache")
	}
	if _, err := db.LoadEmailBody(account.ID, "INBOX", 1); err != nil {
		t.Errorf("archived body was pruned: %v", err)
	}
}

// The classification behind the prune must distinguish "cannot exist in this UID
// space" from "exists but the server no longer shows it".
func TestStaleUIDIsGoneClassification(t *testing.T) {
	cases := []struct {
		name    string
		uid     uint32
		oldest  uint32
		uidNext uint32
		want    bool
	}{
		{name: "above unknown next UID", uid: 99, oldest: 0, uidNext: 2, want: true},
		{name: "inside visible range but absent", uid: 15, oldest: 10, uidNext: 20, want: true},
		{name: "at oldest visible but absent", uid: 10, oldest: 10, uidNext: 20, want: true},
		{name: "older than visible window", uid: 5, oldest: 10, uidNext: 20, want: false},
		{name: "unknown UID space", uid: 5, oldest: 0, uidNext: 0, want: false},
		{name: "unknown next UID but inside visible range", uid: 15, oldest: 10, uidNext: 0, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := staleUIDIsGone(tc.uid, tc.oldest, tc.uidNext); got != tc.want {
				t.Errorf("staleUIDIsGone(%d, %d, %d) = %v, want %v",
					tc.uid, tc.oldest, tc.uidNext, got, tc.want)
			}
		})
	}
}

func TestDeleteEmailMovesMessageToTrashOverIMAP(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	user, account := startTestIMAP(t, func(user *imapmemserver.User) {
		if err := user.Create("INBOX", nil); err != nil {
			t.Fatalf("Create(INBOX): %v", err)
		}
		if err := user.Create("Trash", nil); err != nil {
			t.Fatalf("Create(Trash): %v", err)
		}
		message := []byte("From: sender@example.com\r\nTo: user@example.com\r\nSubject: delete me\r\n\r\nbody")
		if _, err := user.Append("INBOX", bytes.NewReader(message), &imap.AppendOptions{}); err != nil {
			t.Fatalf("Append(INBOX): %v", err)
		}
	})

	service := NewEmailService()
	if err := service.DeleteEmail(account, "INBOX", 1); err != nil {
		t.Fatalf("DeleteEmail: %v", err)
	}

	inbox, err := user.Status("INBOX", &imap.StatusOptions{NumMessages: true})
	if err != nil {
		t.Fatalf("Status(INBOX): %v", err)
	}
	if inbox.NumMessages == nil || *inbox.NumMessages != 0 {
		t.Errorf("INBOX messages = %v, want 0", inbox.NumMessages)
	}
	trash, err := user.Status("Trash", &imap.StatusOptions{NumMessages: true})
	if err != nil {
		t.Fatalf("Status(Trash): %v", err)
	}
	if trash.NumMessages == nil || *trash.NumMessages != 1 {
		t.Errorf("Trash messages = %v, want 1", trash.NumMessages)
	}

	// Deleting from Trash must expunge the message rather than moving it onto
	// itself. The destination UID is 1 because Trash started empty.
	if err := service.DeleteEmail(account, "Trash", 1); err != nil {
		t.Fatalf("DeleteEmail(Trash): %v", err)
	}
	trash, err = user.Status("Trash", &imap.StatusOptions{NumMessages: true})
	if err != nil {
		t.Fatalf("Status(Trash after permanent delete): %v", err)
	}
	if trash.NumMessages == nil || *trash.NumMessages != 0 {
		t.Errorf("Trash messages after permanent delete = %v, want 0", trash.NumMessages)
	}
}

func startTestIMAP(
	t *testing.T,
	setup func(user *imapmemserver.User),
) (*imapmemserver.User, EmailAccount) {
	t.Helper()

	memServer := imapmemserver.New()
	user := imapmemserver.NewUser("user", "pass")
	setup(user)
	memServer.AddUser(user)

	server := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return memServer.NewSession(), nil, nil
		},
		InsecureAuth: true,
		Caps: imap.CapSet{
			imap.CapIMAP4rev1: {},
			imap.CapMove:      {},
			imap.CapUIDPlus:   {},
		},
	})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	t.Cleanup(func() { _ = server.Close() })
	go func() {
		_ = server.Serve(listener)
	}()

	host, portText, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatalf("SplitHostPort: %v", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("Atoi(port): %v", err)
	}
	account := EmailAccount{
		ID:       "test-account",
		Provider: "custom",
		IMAPHost: host,
		IMAPPort: port,
		IMAPUser: "user",
		IMAPPass: "pass",
	}
	return user, account
}
