// Package publish uploads RSS feed files to Cloudflare R2 via the S3-compatible API.
package publish

import (
	"context"
	"fmt"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// ObjectPutter is the subset of *minio.Client that Publisher needs.
// Defined as an interface so tests can inject a fake without hitting the network.
type ObjectPutter interface {
	FPutObject(ctx context.Context, bucket, object, filePath string, opts minio.PutObjectOptions) (minio.UploadInfo, error)
}

// Publisher uploads feed files to an R2 bucket.
type Publisher struct {
	Bucket      string
	ContentType string
	Client      ObjectPutter
}

// New constructs a Publisher that uploads to the given Cloudflare R2 bucket.
// All four arguments are required; a clear error is returned if any is empty.
// The minio client is configured for the S3-compatible R2 endpoint and does not
// connect during construction.
func New(accountID, bucket, accessKeyID, secretAccessKey string) (*Publisher, error) {
	if accountID == "" {
		return nil, fmt.Errorf("publish: account_id is empty")
	}
	if bucket == "" {
		return nil, fmt.Errorf("publish: bucket is empty")
	}
	if accessKeyID == "" {
		return nil, fmt.Errorf("publish: access_key_id is empty")
	}
	if secretAccessKey == "" {
		return nil, fmt.Errorf("publish: secret_access_key is empty")
	}

	endpoint := accountID + ".r2.cloudflarestorage.com"
	client, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKeyID, secretAccessKey, ""),
		Secure: true,
		Region: "auto",
	})
	if err != nil {
		return nil, fmt.Errorf("publish: create minio client: %w", err)
	}

	return &Publisher{
		Bucket:      bucket,
		ContentType: "application/rss+xml",
		Client:      client,
	}, nil
}

// Upload uploads the file at filePath to the R2 bucket under the given object key.
// On success it returns nil. On failure it returns an error that wraps the cause
// and names the bucket and key.
func (p *Publisher) Upload(ctx context.Context, key, filePath string) error {
	ct := p.ContentType
	if ct == "" {
		ct = "application/rss+xml"
	}

	_, err := p.Client.FPutObject(ctx, p.Bucket, key, filePath, minio.PutObjectOptions{
		ContentType: ct,
	})
	if err != nil {
		return fmt.Errorf("publish: PutObject %s/%s: %w", p.Bucket, key, err)
	}
	return nil
}
