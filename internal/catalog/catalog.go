package catalog

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/Denxuan/sdk/internal/installer"
	"github.com/Denxuan/sdk/internal/model"
)

type Client struct {
	HTTP              *http.Client
	CacheDir          string
	IncludePrerelease bool
	Rewrites          []Rewrite
}

type Artifact struct {
	URL      string
	Checksum installer.Checksum
}

type Version struct {
	Number string
	LTS    bool
}

func New() *Client {
	return &Client{HTTP: &http.Client{Timeout: 60 * time.Second}}
}

func NewWithCache(directory string) *Client {
	client := New()
	client.CacheDir = directory
	return client
}

func (c *Client) Versions(ctx context.Context, tool model.Tool) ([]Version, error) {
	if c.CacheDir == "" {
		return c.fetchVersions(ctx, tool)
	}
	cached, cachedAt, cacheErr := c.readVersionsCache(tool)
	if cacheErr == nil && time.Since(cachedAt) < time.Hour && !cachedAt.After(time.Now()) {
		return cached, nil
	}
	versions, err := c.fetchVersions(ctx, tool)
	if err != nil {
		if cacheErr == nil {
			return cached, nil
		}
		return nil, err
	}
	_ = c.writeVersionsCache(tool, versions)
	return versions, nil
}

func (c *Client) RefreshVersions(ctx context.Context, tool model.Tool) ([]Version, error) {
	versions, err := c.fetchVersions(ctx, tool)
	if err != nil {
		return nil, err
	}
	if c.CacheDir != "" {
		_ = c.writeVersionsCache(tool, versions)
	}
	return versions, nil
}

func (c *Client) fetchVersions(ctx context.Context, tool model.Tool) ([]Version, error) {
	switch tool {
	case model.Java:
		return c.javaVersions(ctx)
	case model.Maven:
		return c.mavenVersions(ctx)
	case model.MVND:
		return c.mvndVersions(ctx)
	case model.Gradle:
		return c.gradleVersions(ctx)
	case model.Rust:
		return []Version{{Number: "stable"}, {Number: "beta"}, {Number: "nightly"}}, nil
	case model.Go:
		return c.goVersions(ctx)
	case model.NodeJS:
		return c.nodeVersions(ctx)
	default:
		return nil, fmt.Errorf("remote catalogue for %s is not connected", tool)
	}
}

func (c *Client) Artifact(ctx context.Context, tool model.Tool, version string) (Artifact, error) {
	switch tool {
	case model.Java:
		return c.javaArtifact(ctx, version)
	case model.Maven:
		return c.mavenArtifact(ctx, version)
	case model.MVND:
		return c.mvndArtifact(ctx, version)
	case model.Gradle:
		return c.gradleArtifact(ctx, version)
	case model.Rust:
		return Artifact{}, fmt.Errorf("Rust versions are managed by rustup")
	case model.Go:
		return c.goArtifact(ctx, version)
	case model.NodeJS:
		return c.nodeArtifact(ctx, version)
	default:
		return Artifact{}, fmt.Errorf("unsupported tool %q", tool)
	}
}
