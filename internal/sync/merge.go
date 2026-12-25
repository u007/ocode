package sync

import (
	"encoding/json"
	"fmt"
)

// Merge performs a top-level-key 3-way merge: keys changed only on one
// side since base are taken as-is; keys changed on both sides resolve per
// blobType's conflict policy (local-wins for config, remote-wins for
// secrets — see spec §5). authprofiles merges one level deeper (profile ->
// provider) so edits to different providers of one profile do not conflict.
func Merge(blobType BlobType, base, local, remote json.RawMessage) (json.RawMessage, error) {
	baseMap, err := toMap(base)
	if err != nil {
		return nil, fmt.Errorf("decode base: %w", err)
	}
	localMap, err := toMap(local)
	if err != nil {
		return nil, fmt.Errorf("decode local: %w", err)
	}
	remoteMap, err := toMap(remote)
	if err != nil {
		return nil, fmt.Errorf("decode remote: %w", err)
	}
	if blobType == BlobTypeAuthProfiles {
		return mergeAuthProfiles(baseMap, localMap, remoteMap)
	}
	return mergeTopLevel(blobType, baseMap, localMap, remoteMap)
}

func mergeTopLevel(blobType BlobType, baseMap, localMap, remoteMap map[string]json.RawMessage) (json.RawMessage, error) {
	merged := make(map[string]json.RawMessage, len(remoteMap))
	for k, v := range remoteMap {
		merged[k] = v
	}

	// Apply local-only changes (keys present in local but not in base, or
	// changed in local relative to base when remote hasn't changed them).
	for k, v := range localMap {
		_, inBase := baseMap[k]
		_, inRemote := remoteMap[k]

		if !inBase && !inRemote {
			// New key absent from both base and remote — keep local.
			merged[k] = v
			continue
		}

		if !inBase && inRemote {
			// Key added remotely but not locally — keep remote (already in merged).
			continue
		}

		if inBase && !inRemote {
			// Key deleted remotely — respect deletion (do not add to merged).
			delete(merged, k)
			continue
		}

		// Key exists in base and both sides.
		localChanged := !jsonEqual(baseMap[k], v)
		remoteChanged := !jsonEqual(baseMap[k], remoteMap[k])

		if localChanged && !remoteChanged {
			merged[k] = v // local-only change
		} else if remoteChanged && !localChanged {
			// remote-only change — keep remote (already in merged)
		} else if localChanged && remoteChanged {
			// Both sides changed — conflict policy
			switch blobType {
			case BlobTypeConfig:
				merged[k] = v // local wins
			case BlobTypeAuth:
				// remote wins — keep what's already in merged
			}
		}
		// Neither changed — keep remote (identical to base, already in merged)
	}

	return json.Marshal(merged)
}

// mergeAuthProfiles merges auth.profiles.json (profile -> provider ->
// credential) per profile and per provider. Conflicts on the same provider
// resolve remote-wins like authsecrets. A local deletion is honored only when
// the remote side left that entry unchanged; a remote deletion always wins.
// A missing profile is an empty provider map, so a profile whose last provider
// was removed is merged by provider instead of dropped as a whole.
func mergeAuthProfiles(baseMap, localMap, remoteMap map[string]json.RawMessage) (json.RawMessage, error) {
	merged := make(map[string]json.RawMessage)
	for k := range unionKeys(baseMap, localMap, remoteMap) {
		b, bOK := baseMap[k]
		l, lOK := localMap[k]
		r, rOK := remoteMap[k]
		profile, err := mergeProfileProviders(b, bOK, l, lOK, r, rOK)
		if err != nil {
			return nil, fmt.Errorf("merge profile %q: %w", k, err)
		}
		if len(profile) > 0 {
			raw, err := json.Marshal(profile)
			if err != nil {
				return nil, fmt.Errorf("marshal profile %q: %w", k, err)
			}
			merged[k] = raw
		}
	}
	return json.Marshal(merged)
}

// mergeProfileProviders merges the provider maps of one profile. A profile
// missing from a side is an empty map.
func mergeProfileProviders(baseRaw json.RawMessage, basePresent bool, localRaw json.RawMessage, localPresent bool, remoteRaw json.RawMessage, remotePresent bool) (map[string]json.RawMessage, error) {
	baseMap := make(map[string]json.RawMessage)
	if basePresent {
		var err error
		baseMap, err = decodeObject(baseRaw)
		if err != nil {
			return nil, fmt.Errorf("decode base profile: %w", err)
		}
	}
	localMap := make(map[string]json.RawMessage)
	if localPresent {
		var err error
		localMap, err = decodeObject(localRaw)
		if err != nil {
			return nil, fmt.Errorf("decode local profile: %w", err)
		}
	}
	remoteMap := make(map[string]json.RawMessage)
	if remotePresent {
		var err error
		remoteMap, err = decodeObject(remoteRaw)
		if err != nil {
			return nil, fmt.Errorf("decode remote profile: %w", err)
		}
	}
	merged := make(map[string]json.RawMessage)
	for k := range unionKeys(baseMap, localMap, remoteMap) {
		b, bOK := baseMap[k]
		l, lOK := localMap[k]
		r, rOK := remoteMap[k]
		if val, keep := mergeProviderValue(b, bOK, l, lOK, r, rOK); keep {
			merged[k] = val
		}
	}
	return merged, nil
}

func mergeProviderValue(base json.RawMessage, baseOK bool, local json.RawMessage, localOK bool, remote json.RawMessage, remoteOK bool) (json.RawMessage, bool) {
	switch {
	case !localOK:
		if !remoteOK {
			return nil, false
		}
		if !baseOK {
			return remote, true // remote-only provider
		}
		if jsonEqual(base, remote) {
			return nil, false // local deletion, remote unchanged
		}
		return remote, true // remote change wins over local deletion
	case !remoteOK:
		if !baseOK {
			return local, true // local-only provider
		}
		return nil, false // remote deletion wins
	default:
		if !baseOK {
			return remote, true // both added — remote wins a conflict
		}
		localChanged := !jsonEqual(base, local)
		remoteChanged := !jsonEqual(base, remote)
		if localChanged && !remoteChanged {
			return local, true
		}
		return remote, true // remote-only or both changed — remote wins
	}
}

func unionKeys(maps ...map[string]json.RawMessage) map[string]struct{} {
	keys := make(map[string]struct{})
	for _, m := range maps {
		for k := range m {
			keys[k] = struct{}{}
		}
	}
	return keys
}

func decodeObject(raw json.RawMessage) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	if m == nil {
		m = make(map[string]json.RawMessage)
	}
	return m, nil
}

func toMap(raw json.RawMessage) (map[string]json.RawMessage, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return make(map[string]json.RawMessage), nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	if m == nil {
		return make(map[string]json.RawMessage), nil
	}
	return m, nil
}

func jsonEqual(a, b json.RawMessage) bool {
	var av, bv interface{}
	_ = json.Unmarshal(a, &av)
	_ = json.Unmarshal(b, &bv)
	aj, _ := json.Marshal(av)
	bj, _ := json.Marshal(bv)
	return string(aj) == string(bj)
}
