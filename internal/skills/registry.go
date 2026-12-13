package skills

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

type registryEntry struct {
	manifest Manifest
	content  []byte
}

const MaxVersionsPerSkill = 8

// Registry is immutable after construction. entries contains only the current
// selectable version, while versions retains a bounded embedded history for
// exact resumption of previously pinned Runs.
type Registry struct {
	entries  map[string]registryEntry
	versions map[string]map[string]registryEntry
}

func LoadFS(source fs.FS, root string) (*Registry, error) {
	if source == nil {
		return nil, errors.New("skill filesystem is required")
	}
	if root == "" || !fs.ValidPath(root) {
		return nil, errors.New("skill registry root must be a valid relative path")
	}
	if err := validateDirectoryPath(source, root); err != nil {
		return nil, err
	}
	directories, err := fs.ReadDir(source, root)
	if err != nil {
		return nil, fmt.Errorf("read skill registry: %w", err)
	}
	if len(directories) == 0 || len(directories) > MaxSkills {
		return nil, fmt.Errorf("skill registry must contain between 1 and %d entries", MaxSkills)
	}
	registry := &Registry{
		entries:  make(map[string]registryEntry, len(directories)),
		versions: make(map[string]map[string]registryEntry, len(directories)),
	}
	for _, directory := range directories {
		info, infoErr := directory.Info()
		if infoErr != nil || info.Mode()&fs.ModeSymlink != 0 || !info.IsDir() || !validName(directory.Name()) {
			return nil, fmt.Errorf("invalid skill registry entry %q", directory.Name())
		}
		base := path.Join(root, directory.Name())
		if err := validateRegularFile(source, base, "manifest.json"); err != nil {
			return nil, err
		}
		rawManifest, err := readBoundedFile(source, path.Join(base, "manifest.json"), MaxManifestBytes)
		if err != nil {
			return nil, err
		}
		manifest, err := decodeManifest(rawManifest)
		if err != nil {
			return nil, fmt.Errorf("skill %q manifest: %w", directory.Name(), err)
		}
		if manifest.Name != directory.Name() {
			return nil, fmt.Errorf("skill directory %q does not match manifest name %q", directory.Name(), manifest.Name)
		}
		if err := validateContentPath(manifest.ContentPath); err != nil {
			return nil, fmt.Errorf("skill %q manifest: %w", manifest.Name, err)
		}
		if err := validateRegularFile(source, base, manifest.ContentPath); err != nil {
			return nil, err
		}
		content, err := readBoundedFile(source, path.Join(base, manifest.ContentPath), MaxContentBytes)
		if err != nil {
			return nil, err
		}
		if err := manifest.Validate(content); err != nil {
			return nil, fmt.Errorf("skill %q manifest: %w", manifest.Name, err)
		}
		if _, exists := registry.entries[manifest.Name]; exists {
			return nil, fmt.Errorf("duplicate skill %q", manifest.Name)
		}
		entry := registryEntry{
			manifest: cloneManifest(manifest),
			content:  bytes.Clone(content),
		}
		registry.entries[manifest.Name] = cloneRegistryEntry(entry)
		registry.versions[manifest.Name] = map[string]registryEntry{
			manifest.Version: cloneRegistryEntry(entry),
		}
	}
	return registry, nil
}

func (r *Registry) List(profile domain.Profile) []Manifest {
	if r == nil {
		return nil
	}
	names := make([]string, 0, len(r.entries))
	for name, entry := range r.entries {
		if profile != "" && !containsProfile(entry.manifest.Profiles, profile) {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	manifests := make([]Manifest, 0, len(names))
	for _, name := range names {
		manifests = append(manifests, cloneManifest(r.entries[name].manifest))
	}
	return manifests
}

// ListForContext returns only Skills whose mode metadata and invocation policy
// both permit the supplied activation context.
func (r *Registry) ListForContext(context ExecutionContext, source InvocationSource,
	explicit bool,
) ([]Manifest, error) {
	if r == nil {
		return nil, nil
	}
	if err := context.Validate(); err != nil {
		return nil, err
	}
	if !source.Valid() {
		return nil, fmt.Errorf("invalid Skill invocation source %q", source)
	}
	names := make([]string, 0, len(r.entries))
	for name, entry := range r.entries {
		if entry.manifest.SupportsContext(context) &&
			entry.manifest.AllowsInvocation(source, explicit) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	manifests := make([]Manifest, 0, len(names))
	for _, name := range names {
		manifests = append(manifests, cloneManifest(r.entries[name].manifest))
	}
	return manifests, nil
}

func (r *Registry) Get(name string) (Manifest, bool) {
	if r == nil || !validName(name) {
		return Manifest{}, false
	}
	entry, ok := r.entries[name]
	if !ok {
		return Manifest{}, false
	}
	return cloneManifest(entry.manifest), true
}

func (r *Registry) Validate() error {
	if r == nil || len(r.entries) == 0 || len(r.entries) > MaxSkills ||
		len(r.versions) != len(r.entries) {
		return errors.New("skill registry is empty or exceeds its bound")
	}
	names := make([]string, 0, len(r.entries))
	for name := range r.entries {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		entry := r.entries[name]
		if name != entry.manifest.Name {
			return fmt.Errorf("skill registry key %q does not match manifest name", name)
		}
		if err := entry.manifest.Validate(entry.content); err != nil {
			return fmt.Errorf("skill %q manifest: %w", name, err)
		}
		versions, found := r.versions[name]
		if !found || len(versions) == 0 || len(versions) > MaxVersionsPerSkill {
			return fmt.Errorf("skill %q version history is missing or exceeds its bound", name)
		}
		for version, versioned := range versions {
			if version != versioned.manifest.Version || name != versioned.manifest.Name {
				return fmt.Errorf("skill %q version history key is invalid", name)
			}
			if err := versioned.manifest.Validate(versioned.content); err != nil {
				return fmt.Errorf("skill %q version %q manifest: %w", name, version, err)
			}
		}
		current, found := versions[entry.manifest.Version]
		if !found || !sameRegistryEntry(current, entry) {
			return fmt.Errorf("skill %q current version is not pinned in its history", name)
		}
	}
	return nil
}

func (r *Registry) version(name string, version string) (registryEntry, bool) {
	if r == nil || !validName(name) || !validCoreVersion(version) {
		return registryEntry{}, false
	}
	versions, found := r.versions[name]
	if !found {
		return registryEntry{}, false
	}
	entry, found := versions[version]
	return entry, found
}

func (r *Registry) mergeHistory(history *Registry) error {
	if r == nil || history == nil {
		return errors.New("current and historical skill registries are required")
	}
	if err := r.Validate(); err != nil {
		return err
	}
	if err := history.Validate(); err != nil {
		return err
	}
	for name, historyVersions := range history.versions {
		currentVersions, found := r.versions[name]
		if !found {
			return fmt.Errorf("historical skill %q has no current version", name)
		}
		for version, entry := range historyVersions {
			if existing, exists := currentVersions[version]; exists {
				if !sameRegistryEntry(existing, entry) {
					return fmt.Errorf("historical skill %q version %q conflicts with current content", name, version)
				}
				continue
			}
			if len(currentVersions) >= MaxVersionsPerSkill {
				return fmt.Errorf("skill %q version history exceeds %d entries", name, MaxVersionsPerSkill)
			}
			currentVersions[version] = cloneRegistryEntry(entry)
		}
	}
	return r.Validate()
}

func cloneRegistryEntry(entry registryEntry) registryEntry {
	return registryEntry{manifest: cloneManifest(entry.manifest), content: bytes.Clone(entry.content)}
}

func sameRegistryEntry(left registryEntry, right registryEntry) bool {
	return left.manifest.Protocol == right.manifest.Protocol &&
		left.manifest.Name == right.manifest.Name &&
		left.manifest.Version == right.manifest.Version &&
		left.manifest.Description == right.manifest.Description &&
		slices.Equal(left.manifest.Profiles, right.manifest.Profiles) &&
		slices.Equal(left.manifest.Surfaces, right.manifest.Surfaces) &&
		slices.Equal(left.manifest.Phases, right.manifest.Phases) &&
		slices.Equal(left.manifest.Roles, right.manifest.Roles) &&
		left.manifest.UserInvocable == right.manifest.UserInvocable &&
		left.manifest.ModelInvocable == right.manifest.ModelInvocable &&
		left.manifest.ExplicitOnly == right.manifest.ExplicitOnly &&
		slices.Equal(left.manifest.ToolDependencies, right.manifest.ToolDependencies) &&
		left.manifest.ContentPath == right.manifest.ContentPath &&
		left.manifest.ContentSHA256 == right.manifest.ContentSHA256 &&
		left.manifest.ContentBytes == right.manifest.ContentBytes &&
		left.manifest.ContentTokenUpperBound == right.manifest.ContentTokenUpperBound &&
		bytes.Equal(left.content, right.content)
}

func decodeManifest(raw []byte) (Manifest, error) {
	if len(raw) == 0 || len(raw) > MaxManifestBytes {
		return Manifest{}, fmt.Errorf("manifest must contain between 1 and %d bytes", MaxManifestBytes)
	}
	if !utf8.Valid(raw) {
		return Manifest{}, errors.New("manifest must be valid UTF-8 JSON")
	}
	if err := rejectDuplicateManifestFields(raw); err != nil {
		return Manifest{}, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var manifest Manifest
	if err := decoder.Decode(&manifest); err != nil {
		return Manifest{}, fmt.Errorf("decode strict JSON: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return Manifest{}, errors.New("manifest contains trailing JSON data")
	}
	return manifest, nil
}

// DecodeManifestMetadata strictly decodes a bounded manifest without treating
// its body as trusted instructions. Callers must still validate it with the
// exact content bytes before use.
func DecodeManifestMetadata(raw []byte) (Manifest, error) {
	manifest, err := decodeManifest(raw)
	return cloneManifest(manifest), err
}

func rejectDuplicateManifestFields(raw []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	opening, err := decoder.Token()
	if err != nil {
		return fmt.Errorf("decode strict JSON: %w", err)
	}
	if opening != json.Delim('{') {
		return errors.New("manifest must be a JSON object")
	}
	seen := make(map[string]struct{})
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return fmt.Errorf("decode strict JSON: %w", err)
		}
		field, ok := token.(string)
		if !ok {
			return errors.New("manifest contains a non-string field name")
		}
		if _, exists := seen[field]; exists {
			return fmt.Errorf("manifest contains duplicate field %q", field)
		}
		seen[field] = struct{}{}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return fmt.Errorf("decode strict JSON field %q: %w", field, err)
		}
	}
	closing, err := decoder.Token()
	if err != nil || closing != json.Delim('}') {
		return errors.New("manifest JSON object is not closed")
	}
	return nil
}

func readBoundedFile(source fs.FS, name string, limit int) ([]byte, error) {
	file, err := source.Open(name)
	if err != nil {
		return nil, fmt.Errorf("open skill file %q: %w", name, err)
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err != nil {
		return nil, fmt.Errorf("read skill file %q: %w", name, err)
	}
	if len(content) > limit {
		return nil, fmt.Errorf("skill file %q exceeds %d bytes", name, limit)
	}
	return content, nil
}

func validateRegularFile(source fs.FS, base string, relative string) error {
	current := base
	parts := strings.Split(relative, "/")
	for index, part := range parts {
		entries, err := fs.ReadDir(source, current)
		if err != nil {
			return fmt.Errorf("read skill path %q: %w", current, err)
		}
		var found fs.DirEntry
		for _, entry := range entries {
			if entry.Name() == part {
				found = entry
				break
			}
		}
		if found == nil {
			return fmt.Errorf("skill file %q not found", path.Join(current, part))
		}
		info, err := found.Info()
		if err != nil {
			return fmt.Errorf("inspect skill path %q: %w", path.Join(current, part), err)
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("skill path %q cannot contain symbolic links", path.Join(current, part))
		}
		last := index == len(parts)-1
		if !last && !info.IsDir() {
			return fmt.Errorf("skill path %q must be a directory", path.Join(current, part))
		}
		if last {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("skill path %q must be a regular file", path.Join(current, part))
			}
		}
		current = path.Join(current, part)
	}
	return nil
}

func validateDirectoryPath(source fs.FS, relative string) error {
	if relative == "." {
		return nil
	}
	current := "."
	for _, part := range strings.Split(relative, "/") {
		entries, err := fs.ReadDir(source, current)
		if err != nil {
			return fmt.Errorf("read skill registry path %q: %w", current, err)
		}
		var found fs.DirEntry
		for _, entry := range entries {
			if entry.Name() == part {
				found = entry
				break
			}
		}
		if found == nil {
			return fmt.Errorf("skill registry path %q not found", path.Join(current, part))
		}
		info, err := found.Info()
		if err != nil {
			return fmt.Errorf("inspect skill registry path %q: %w", path.Join(current, part), err)
		}
		if info.Mode()&fs.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("skill registry path %q must be a real directory", path.Join(current, part))
		}
		current = path.Join(current, part)
	}
	return nil
}

func containsProfile(profiles []domain.Profile, profile domain.Profile) bool {
	for _, candidate := range profiles {
		if candidate == profile {
			return true
		}
	}
	return false
}
