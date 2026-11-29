package github

import (
	"context"
	"fmt"
)

// NewestReleaseAssets selects by publication time, including prereleases but never drafts.
// Collection scans must finish: an incomplete asset list is not evidence of supported platforms.
func (c *Client) NewestReleaseAssets(ctx context.Context, repo Repository) (string, []Asset, error) {
	base := "/repositories/" + repo.ID + "/releases"
	var newest *Release
	for key := base + "?per_page=100"; key != ""; {
		page, err := c.Fetch(ctx, key, "", "")
		if err != nil {
			return "", nil, err
		}
		releases, err := DecodeReleases(page.Body)
		if err != nil {
			return "", nil, fmt.Errorf("import releases: %w", err)
		}
		for _, r := range releases {
			if !r.Draft && r.PublishedAt != nil && (newest == nil || r.PublishedAt.After(*newest.PublishedAt)) {
				newest = &r
			}
		}
		key = page.Next
	}
	if newest == nil {
		return "", []Asset{}, nil
	}
	assets := []Asset{}
	for key := base + "/" + string(newest.ID) + "/assets?per_page=100"; key != ""; {
		page, err := c.Fetch(ctx, key, "", "")
		if err != nil {
			return "", nil, err
		}
		items, err := DecodeAssets(page.Body, repo.Owner, repo.Name)
		if err != nil {
			return "", nil, fmt.Errorf("import assets: %w", err)
		}
		assets = append(assets, items...)
		key = page.Next
	}
	return newest.Tag, assets, nil
}
