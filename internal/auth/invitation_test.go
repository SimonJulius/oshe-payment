package auth

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/SimonJulius/oshe-payment/internal/notification"
	"github.com/SimonJulius/oshe-payment/internal/platform/postgres"
)

func TestTenantInvitationIntegration(t *testing.T) {
	dsn := os.Getenv("AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set AUTH_TEST_DATABASE_URL to a disposable database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := postgres.Migrate(ctx, dsn, "up"); err != nil {
		t.Fatal(err)
	}
	pool, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	service, err := NewInvitationService(pool, notification.NewService(notification.NewStore(pool)), "https://localhost:5173/invitations/accept", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	request := TenantInviteRequest{"owner@example.test", "Example Business", "ng", Registered}
	first, err := service.IssueTenantInvitation(ctx, "test-issuer", "test-request", request)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := service.IssueTenantInvitation(ctx, "test-issuer", "test-request", request)
	if err != nil || retry.ID != first.ID || !retry.ExpiresAt.Equal(first.ExpiresAt) {
		t.Fatalf("retry returned a different invitation: %v", err)
	}
	request.BusinessName = "Different Business"
	if _, err := service.IssueTenantInvitation(ctx, "test-issuer", "test-request", request); !errors.Is(err, ErrInvitationConflict) {
		t.Fatalf("expected invitation conflict, got %v", err)
	}

	var country string
	var digestLength, emails int
	err = pool.QueryRow(ctx, `
		SELECT operation_country, octet_length(token_digest),
		       (SELECT count(*) FROM notification.messages WHERE idempotency_key = $2 AND scope = 'platform')
		FROM auth.tenant_invitations WHERE id = $1
	`, first.ID, "tenant-invitation:"+first.ID).Scan(&country, &digestLength, &emails)
	if err != nil || country != "NG" || digestLength != 32 || emails != 1 {
		t.Fatalf("unexpected invitation state: country=%q digestLength=%d emails=%d err=%v", country, digestLength, emails, err)
	}
}
