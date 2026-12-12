package sc

import (
	"context"
	"sort"
)

// SharedLun is a LUN number one server sees for more than one volume.
//
// The array numbers LUNs per front-end port pair, not per server, and maps
// each volume through one pair that the volume keeps; MapToServer takes no
// LUN request. Two volumes on one server can therefore both be LUN 1, one on
// each pair. That is valid SCSI, but a host-side rescan of "- - 1" on the
// server's HBAs reaches both volumes, and can re-add one that the node has
// just released (see docs/operations.md, "Shared LUN numbers").
type SharedLun struct {
	ServerID string
	Server   string
	Lun      int
	Volumes  []string // volume names, sorted
}

// SharedLuns lists every LUN number that a server sees for more than one
// volume, across the whole array, with two list calls.
func (c *Client) SharedLuns(ctx context.Context) ([]SharedLun, error) {
	var maps []Mapping
	if err := c.GetList(ctx, "ScMapping", nil, &maps); err != nil {
		return nil, err
	}
	var profiles []MappingProfile
	if err := c.GetList(ctx, "ScMappingProfile", nil, &profiles); err != nil {
		return nil, err
	}
	volumeOf := map[string]*Ref{}
	for i := range profiles {
		volumeOf[profiles[i].InstanceID] = profiles[i].Volume
	}
	type key struct {
		server string
		lun    int
	}
	names := map[string]string{}
	volumes := map[key]map[string]bool{}
	for _, m := range maps {
		if m.Server == nil {
			continue
		}
		v := m.Volume
		if v == nil && m.Profile != nil {
			v = volumeOf[m.Profile.ID()]
		}
		if v == nil {
			continue
		}
		k := key{m.Server.ID(), m.Lun}
		names[k.server] = m.Server.InstanceName
		if volumes[k] == nil {
			volumes[k] = map[string]bool{}
		}
		volumes[k][v.InstanceName] = true
	}
	return sharedLuns(volumes, names, func(k key) (string, int) { return k.server, k.lun }), nil
}

// ServerSharedLuns is SharedLuns for one server, from that server's MappingList.
func (c *Client) ServerSharedLuns(ctx context.Context, serverID string) ([]SharedLun, error) {
	var maps []Mapping
	if err := c.Get(ctx, "StorageCenter/ScServer/"+serverID+"/MappingList", &maps); err != nil {
		return nil, err
	}
	names := map[string]string{}
	volumes := map[int]map[string]bool{}
	for _, m := range maps {
		if m.Volume == nil {
			continue
		}
		if m.Server != nil {
			names[serverID] = m.Server.InstanceName
		}
		if volumes[m.Lun] == nil {
			volumes[m.Lun] = map[string]bool{}
		}
		volumes[m.Lun][m.Volume.InstanceName] = true
	}
	return sharedLuns(volumes, names, func(l int) (string, int) { return serverID, l }), nil
}

func sharedLuns[K comparable](volumes map[K]map[string]bool, names map[string]string, split func(K) (string, int)) []SharedLun {
	var out []SharedLun
	for k, set := range volumes {
		if len(set) < 2 {
			continue
		}
		server, lun := split(k)
		s := SharedLun{ServerID: server, Server: names[server], Lun: lun}
		for v := range set {
			s.Volumes = append(s.Volumes, v)
		}
		sort.Strings(s.Volumes)
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Server != out[j].Server {
			return out[i].Server < out[j].Server
		}
		return out[i].Lun < out[j].Lun
	})
	return out
}
