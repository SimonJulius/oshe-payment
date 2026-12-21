// Package auth owns account invitations and their activation credentials.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/SimonJulius/oshe-payment/internal/notification"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type RegistrationStatus string

const (
	Registered   RegistrationStatus = "registered"
	Unregistered RegistrationStatus = "unregistered"
)

var (
	ErrInvalidInvitation  = errors.New("invalid tenant invitation")
	ErrInvitationConflict = errors.New("invitation key already used for different details")
)

type TenantInviteRequest struct {
	AdminEmail         string
	BusinessName       string
	OperationCountry   string
	RegistrationStatus RegistrationStatus
}

type InvitationReceipt struct {
	ID        string
	ExpiresAt time.Time
}

type InvitationService struct {
	pool          *pgxpool.Pool
	notifications *notification.Service
	activationURL url.URL
	lifetime      time.Duration
}

// activationURL is a configured, trusted HTTPS portal URL, including the
// activation route. Notification enforces HTTPS for all invitation links.
func NewInvitationService(pool *pgxpool.Pool, notifications *notification.Service, activationURL string, lifetime time.Duration) (*InvitationService, error) {
	u, err := url.Parse(activationURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || lifetime < time.Second {
		return nil, errors.New("invalid invitation service configuration")
	}
	return &InvitationService{pool: pool, notifications: notifications, activationURL: *u, lifetime: lifetime}, nil
}

// IssueTenantInvitation is an internal operation. The caller must derive
// issuerID from a verified session and authorize OSHE_PLATFORM_USER before
// invoking it. The request key identifies a retry by the same issuer.
func (s *InvitationService) IssueTenantInvitation(ctx context.Context, issuerID, requestKey string, request TenantInviteRequest) (InvitationReceipt, error) {
	request.AdminEmail = strings.TrimSpace(request.AdminEmail)
	request.BusinessName = strings.TrimSpace(request.BusinessName)
	request.OperationCountry = strings.ToUpper(strings.TrimSpace(request.OperationCountry))
	address, err := mail.ParseAddress(request.AdminEmail)
	if err != nil || address.Address != request.AdminEmail || len(request.AdminEmail) > 254 ||
		request.BusinessName == "" || len(request.BusinessName) > 256 ||
		!countryCodeShape(request.OperationCountry) ||
		(request.RegistrationStatus != Registered && request.RegistrationStatus != Unregistered) ||
		strings.TrimSpace(issuerID) == "" || len(issuerID) > 128 ||
		strings.TrimSpace(requestKey) == "" || len(requestKey) > 128 {
		return InvitationReceipt{}, ErrInvalidInvitation
	}

	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return InvitationReceipt{}, fmt.Errorf("generate invitation token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(secret[:])
	digest := sha256.Sum256([]byte(token))
	var receipt InvitationReceipt

	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO auth.tenant_invitations
				(issuer_id, request_key, admin_email, business_name, operation_country, registration_status, token_digest, expires_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, now() + $8::bigint * interval '1 second')
			ON CONFLICT (issuer_id, request_key) DO NOTHING
			RETURNING id::text, expires_at`,
			issuerID, requestKey, request.AdminEmail, request.BusinessName, request.OperationCountry,
			request.RegistrationStatus, digest[:], int64(s.lifetime/time.Second),
		).Scan(&receipt.ID, &receipt.ExpiresAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return readTenantInviteRetry(ctx, tx, issuerID, requestKey, request, &receipt)
		}
		if err != nil {
			return err
		}

		link := s.activationURL
		query := link.Query()
		query.Set("token", token)
		link.RawQuery = query.Encode()
		_, err = s.notifications.EnqueueTx(ctx, tx, notification.Request{
			Scope:          notification.PlatformScope(),
			IdempotencyKey: "tenant-invitation:" + receipt.ID,
			Recipient:      request.AdminEmail,
			Template:       notification.InvitationTemplate,
			ExpiresAt:      receipt.ExpiresAt,
			Data: map[string]string{
				"name":           request.AdminEmail,
				"inviter":        "Oshe Pay",
				"organization":   request.BusinessName,
				"invitation_url": link.String(),
			},
		})
		return err
	})
	if err != nil {
		return InvitationReceipt{}, err
	}
	return receipt, nil
}

func readTenantInviteRetry(ctx context.Context, tx pgx.Tx, issuerID, requestKey string, request TenantInviteRequest, receipt *InvitationReceipt) error {
	var stored TenantInviteRequest
	err := tx.QueryRow(ctx, `
		SELECT id::text, expires_at, admin_email, business_name, operation_country, registration_status
		FROM auth.tenant_invitations WHERE issuer_id = $1 AND request_key = $2`, issuerID, requestKey,
	).Scan(&receipt.ID, &receipt.ExpiresAt, &stored.AdminEmail, &stored.BusinessName, &stored.OperationCountry, &stored.RegistrationStatus)
	if err != nil {
		return err
	}
	if stored != request {
		return ErrInvitationConflict
	}
	return nil
}

func countryCodeShape(country string) bool {
	return len(country) == 2 && country[0] >= 'A' && country[0] <= 'Z' && country[1] >= 'A' && country[1] <= 'Z'
}
