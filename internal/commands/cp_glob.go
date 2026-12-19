package commands

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strings"
)

func hasGlobMeta(p string) bool {
	return strings.ContainsAny(p, "*?[")
}

// expandRemoteSources expands shell-style glob patterns in remote sources by
// listing directories on the agent and matching entries client-side.
func expandRemoteSources(ctx context.Context, ns string, sources []string, factory cpAgentFactory) ([]string, error) {
	var expanded []string
	for _, src := range sources {
		if !isRemote(src) {
			expanded = append(expanded, src)
			continue
		}
		name, pattern := parseRemote(src)
		if !hasGlobMeta(pattern) {
			expanded = append(expanded, src)
			continue
		}
		if name == "" {
			return nil, fmt.Errorf("remote path %q must be formatted as <name>:<path>", src)
		}

		ac, err := factory(ctx, ns, name)
		if err != nil {
			return nil, fmt.Errorf("source %s: %w", name, err)
		}
		matches, expandErr := expandRemoteGlob(ctx, ac, name, pattern)
		ac.Close()
		if expandErr != nil {
			return nil, expandErr
		}
		if len(matches) == 0 {
			return nil, fmt.Errorf("no remote files match pattern %q", src)
		}
		expanded = append(expanded, matches...)
	}
	return expanded, nil
}

func expandRemoteGlob(ctx context.Context, ac cpAgent, name, pattern string) ([]string, error) {
	clean := cleanRemotePath(pattern)
	trimmed := strings.TrimPrefix(clean, "/")
	var segments []string
	if trimmed != "" {
		segments = strings.Split(trimmed, "/")
	}
	if len(segments) == 0 {
		return []string{name + ":" + clean}, nil
	}
	metaIdx := -1
	for i, seg := range segments {
		if _, err := path.Match(seg, ""); err != nil {
			return nil, fmt.Errorf("invalid remote glob pattern %q: %w", name+":"+pattern, err)
		}
		if metaIdx == -1 && hasGlobMeta(seg) {
			metaIdx = i
		}
	}
	if metaIdx == -1 {
		return []string{name + ":" + clean}, nil
	}

	base := "/"
	if metaIdx > 0 {
		base = "/" + strings.Join(segments[:metaIdx], "/")
	}
	matches, err := matchRemoteSegments(ctx, ac, base, segments[metaIdx:])
	if err != nil {
		return nil, fmt.Errorf("expand remote glob %s:%s: %w", name, pattern, err)
	}
	sort.Strings(matches)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		out = append(out, name+":"+m)
	}
	return out, nil
}

func matchRemoteSegments(ctx context.Context, ac cpAgent, dir string, segments []string) ([]string, error) {
	if len(segments) == 0 {
		return []string{dir}, nil
	}
	seg := segments[0]
	if seg == "" {
		return matchRemoteSegments(ctx, ac, dir, segments[1:])
	}
	listing, err := ac.ListFiles(ctx, dir)
	if err != nil {
		return nil, err
	}
	var matches []string
	for _, entry := range listing.Entries {
		ok, err := path.Match(seg, entry.Name)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		child := path.Join(dir, entry.Name)
		if len(segments) == 1 {
			matches = append(matches, child)
			continue
		}
		if entry.IsDir {
			sub, err := matchRemoteSegments(ctx, ac, child, segments[1:])
			if err != nil {
				return nil, err
			}
			matches = append(matches, sub...)
		}
	}
	return matches, nil
}
