package publish_test

import (
	"context"
	"errors"
	"testing"

	"github.com/gritive/krss/internal/publish"
	"github.com/minio/minio-go/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeObjectPutter records the arguments of the most recent FPutObject call.
type fakeObjectPutter struct {
	calledBucket   string
	calledObject   string
	calledFilePath string
	calledOpts     minio.PutObjectOptions
	calledCtx      context.Context
	returnErr      error
}

func (f *fakeObjectPutter) FPutObject(
	ctx context.Context,
	bucket, object, filePath string,
	opts minio.PutObjectOptions,
) (minio.UploadInfo, error) {
	f.calledCtx = ctx
	f.calledBucket = bucket
	f.calledObject = object
	f.calledFilePath = filePath
	f.calledOpts = opts
	return minio.UploadInfo{}, f.returnErr
}

// TestUpload_HappyPath verifies that Upload calls FPutObject with the correct arguments.
func TestUpload_HappyPath(t *testing.T) {
	fake := &fakeObjectPutter{}
	p := &publish.Publisher{
		Bucket:      "krss",
		ContentType: "application/rss+xml",
		Client:      fake,
	}

	ctx := context.Background()
	err := p.Upload(ctx, "kstartup.xml", "/tmp/feeds/kstartup.xml")
	require.NoError(t, err)

	assert.Equal(t, ctx, fake.calledCtx)
	assert.Equal(t, "krss", fake.calledBucket)
	assert.Equal(t, "kstartup.xml", fake.calledObject)
	assert.Equal(t, "/tmp/feeds/kstartup.xml", fake.calledFilePath)
	assert.Equal(t, "application/rss+xml", fake.calledOpts.ContentType)
}

// TestUpload_EmptyContentType verifies that an empty ContentType on the Publisher
// falls back to application/rss+xml.
func TestUpload_EmptyContentType(t *testing.T) {
	fake := &fakeObjectPutter{}
	p := &publish.Publisher{
		Bucket:      "krss",
		ContentType: "", // intentionally empty
		Client:      fake,
	}

	err := p.Upload(context.Background(), "tips.xml", "/tmp/feeds/tips.xml")
	require.NoError(t, err)
	assert.Equal(t, "application/rss+xml", fake.calledOpts.ContentType)
}

// TestUpload_ErrorWrapped verifies that a client error is wrapped and includes
// the bucket and key in the message.
func TestUpload_ErrorWrapped(t *testing.T) {
	sentinel := errors.New("connection refused")
	fake := &fakeObjectPutter{returnErr: sentinel}
	p := &publish.Publisher{
		Bucket:      "krss",
		ContentType: "application/rss+xml",
		Client:      fake,
	}

	err := p.Upload(context.Background(), "tips.xml", "/tmp/feeds/tips.xml")
	require.Error(t, err)
	assert.True(t, errors.Is(err, sentinel), "error should wrap the original cause")
	assert.Contains(t, err.Error(), "krss")
	assert.Contains(t, err.Error(), "tips.xml")
}

// TestNew_MissingArgs verifies that New returns a descriptive error for each
// missing argument.
func TestNew_MissingArgs(t *testing.T) {
	tests := []struct {
		name            string
		accountID       string
		bucket          string
		accessKeyID     string
		secretAccessKey string
		wantContains    string
	}{
		{"empty accountID", "", "bucket", "key", "secret", "account_id"},
		{"empty bucket", "acct", "", "key", "secret", "bucket"},
		{"empty accessKeyID", "acct", "bucket", "", "secret", "access_key_id"},
		{"empty secretAccessKey", "acct", "bucket", "key", "", "secret_access_key"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, err := publish.New(tc.accountID, tc.bucket, tc.accessKeyID, tc.secretAccessKey)
			require.Error(t, err)
			assert.Nil(t, p)
			assert.Contains(t, err.Error(), tc.wantContains)
		})
	}
}

// TestNew_ValidArgs verifies that New with all arguments present returns a Publisher
// with the expected bucket and content type. minio.New does not connect, so this is safe.
func TestNew_ValidArgs(t *testing.T) {
	p, err := publish.New("acct", "bucket", "key", "secret")
	require.NoError(t, err)
	require.NotNil(t, p)
	assert.Equal(t, "bucket", p.Bucket)
	assert.Equal(t, "application/rss+xml", p.ContentType)
	assert.NotNil(t, p.Client)
}
