// Package publish uploads generated RSS files to Cloudflare R2 by shelling out
// to wrangler. This avoids AWS-compatible SDK / credential plumbing: wrangler
// handles auth via its own config or the CLOUDFLARE_API_TOKEN env var.
//
// The exact CLI surface used is:
//
//	wrangler r2 object put <bucket>/<key> --file=<path> --content-type=<type> --remote
//
// This was tested against wrangler 3.x. If you upgrade wrangler and the flags
// change, adjust the arg slice in Upload.
package publish

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
)

// Runner executes a wrangler invocation. args is everything after "wrangler"
// (e.g. ["r2","object","put","krss/foo.xml","--file=...","--content-type=..."]).
// It returns wrangler's combined stdout+stderr and an error if the command
// failed (non-zero exit or couldn't be started).
type Runner func(ctx context.Context, args []string) (output []byte, err error)

// Publisher uploads RSS files to a Cloudflare R2 bucket via wrangler.
type Publisher struct {
	Bucket      string
	ContentType string // default "application/rss+xml"
	Run         Runner // nil => the default exec-based runner
}

// New returns a Publisher with ContentType set to "application/rss+xml" and
// Run set to the default exec-based runner.
func New(bucket string) *Publisher {
	return &Publisher{
		Bucket:      bucket,
		ContentType: "application/rss+xml",
		Run:         defaultRunner,
	}
}

// Upload puts filePath into the bucket under key (e.g. key="kstartup.xml").
// It shells out to wrangler using the --remote flag to target the real R2
// bucket rather than the local simulator.
func (p *Publisher) Upload(ctx context.Context, key, filePath string) error {
	contentType := p.ContentType
	if contentType == "" {
		contentType = "application/rss+xml"
	}

	args := []string{
		"r2",
		"object",
		"put",
		p.Bucket + "/" + key,
		"--file=" + filePath,
		"--content-type=" + contentType,
		"--remote",
	}

	run := p.Run
	if run == nil {
		run = defaultRunner
	}

	output, err := run(ctx, args)
	if err != nil {
		return fmt.Errorf("publish: \"wrangler r2 object put %s/%s\" failed: %w\n--- wrangler output ---\n%s",
			p.Bucket, key, err, output)
	}
	return nil
}

// defaultRunner is the exec-based Runner used when Publisher.Run is nil.
// It looks up wrangler in PATH first to give a clear error when it is missing,
// then runs the command and returns combined stdout+stderr.
func defaultRunner(ctx context.Context, args []string) ([]byte, error) {
	if _, err := exec.LookPath("wrangler"); err != nil {
		return nil, fmt.Errorf("publish: wrangler not found in PATH (install it or set PATH in the systemd unit): %w",
			errors.Join(err))
	}
	cmd := exec.CommandContext(ctx, "wrangler", args...)
	return cmd.CombinedOutput()
}
