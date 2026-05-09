package auth

import (
	"context"
	"testing"

	"google.golang.org/grpc/metadata"
)

func TestUserSubjectRoundTrip(t *testing.T) {
	ctx := WithUserSubject(context.Background(), "customer-42")
	got, ok := UserSubjectFromContext(ctx)
	if !ok || got != "customer-42" {
		t.Fatalf("got (%q,%v), want (\"customer-42\", true)", got, ok)
	}
}

func TestUserSubjectFromIncoming(t *testing.T) {
	md := metadata.Pairs(UserMDKey, "customer-7")
	ctx := metadata.NewIncomingContext(context.Background(), md)
	got, ok := UserSubjectFromIncoming(ctx)
	if !ok || got != "customer-7" {
		t.Fatalf("got (%q,%v), want (\"customer-7\", true)", got, ok)
	}
}

func TestUserSubjectFromIncomingMissing(t *testing.T) {
	if _, ok := UserSubjectFromIncoming(context.Background()); ok {
		t.Fatal("expected ok=false on bare context")
	}
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(UserMDKey, ""))
	if _, ok := UserSubjectFromIncoming(ctx); ok {
		t.Fatal("expected ok=false on empty metadata value")
	}
}
