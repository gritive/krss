package publish_test

import (
	"context"
	"errors"
	"testing"

	"github.com/gritive/krss/internal/publish"
	"github.com/stretchr/testify/require"
)

// Test 1: Happy path — Upload calls Run with the exact expected argv.
// Test 2 (default ContentType): Publisher with empty ContentType still sends
// --content-type=application/rss+xml; here ContentType is left zero-value so
// both are covered by this single case.
func TestUpload_HappyPath_ExactArgv(t *testing.T) {
	var gotCtx context.Context
	var gotArgs []string

	fake := func(ctx context.Context, args []string) ([]byte, error) {
		gotCtx = ctx
		gotArgs = args
		return nil, nil
	}

	p := &publish.Publisher{Bucket: "krss", Run: fake}
	ctx := context.Background()

	err := p.Upload(ctx, "kstartup.xml", "/tmp/feeds/kstartup.xml")
	require.NoError(t, err)

	want := []string{
		"r2",
		"object",
		"put",
		"krss/kstartup.xml",
		"--file=/tmp/feeds/kstartup.xml",
		"--content-type=application/rss+xml",
		"--remote",
	}
	require.Equal(t, want, gotArgs)
	require.Equal(t, ctx, gotCtx)
}

// Test 3: Custom ContentType is forwarded as-is.
func TestUpload_CustomContentType(t *testing.T) {
	var gotArgs []string

	fake := func(ctx context.Context, args []string) ([]byte, error) {
		gotArgs = args
		return nil, nil
	}

	p := &publish.Publisher{Bucket: "b", ContentType: "text/xml", Run: fake}

	err := p.Upload(context.Background(), "feed.xml", "/tmp/feed.xml")
	require.NoError(t, err)

	require.Contains(t, gotArgs, "--content-type=text/xml")
}

// Test 4: When Runner returns an error, Upload returns an error that wraps the
// cause and includes both the wrangler output text and the bucket/key.
func TestUpload_WranglerFailureSurfacesOutput(t *testing.T) {
	wranglerOutput := []byte("Authentication error [code: 10000]")
	underlying := errors.New("exit status 1")

	fake := func(ctx context.Context, args []string) ([]byte, error) {
		return wranglerOutput, underlying
	}

	p := &publish.Publisher{Bucket: "mybucket", ContentType: "application/rss+xml", Run: fake}

	err := p.Upload(context.Background(), "feed.xml", "/tmp/feed.xml")
	require.Error(t, err)

	// The wrangler output must be visible to the operator.
	require.Contains(t, err.Error(), "Authentication error")

	// The underlying cause must be wrapped (errors.Is must work).
	require.True(t, errors.Is(err, underlying), "err should wrap the underlying error")

	// The error must mention the bucket and key so the operator can identify the upload.
	require.Contains(t, err.Error(), "mybucket")
	require.Contains(t, err.Error(), "feed.xml")
}

// Test 5: The context passed to Upload is threaded through to Runner.
func TestUpload_CtxThreaded(t *testing.T) {
	type ctxKey struct{}
	var gotCtx context.Context

	fake := func(ctx context.Context, args []string) ([]byte, error) {
		gotCtx = ctx
		return nil, nil
	}

	p := &publish.Publisher{Bucket: "krss", Run: fake}
	sentCtx := context.WithValue(context.Background(), ctxKey{}, "marker")

	err := p.Upload(sentCtx, "kstartup.xml", "/tmp/feeds/kstartup.xml")
	require.NoError(t, err)
	require.Equal(t, sentCtx, gotCtx)
}

// Test 6: New sets all defaults correctly.
func TestNew_SetsDefaults(t *testing.T) {
	p := publish.New("krss")

	require.Equal(t, "krss", p.Bucket)
	require.Equal(t, "application/rss+xml", p.ContentType)
	require.NotNil(t, p.Run)
}

// Test 7 (optional): default runner returns a clear "not found in PATH" error
// when wrangler is not installed. We exercise this by clearing PATH via
// t.Setenv and calling Upload with a nil Run (so the default runner is used).
func TestUpload_DefaultRunner_WranglerNotInPATH(t *testing.T) {
	t.Setenv("PATH", "")

	p := publish.New("krss") // Run is defaultRunner
	p.Run = nil              // ensure nil → falls back to defaultRunner inside Upload

	err := p.Upload(context.Background(), "feed.xml", "/tmp/feed.xml")
	require.Error(t, err)
	require.Contains(t, err.Error(), "wrangler not found in PATH")
}
