package appvpn

// resolveUIDs finds the UID of each selected app. An app that cannot be read
// (being updated, volume not mounted yet) keeps its last known UID, so its
// rules stay, and is listed in missing. lookup returns 0 for an app that
// cannot use the VPN.
func resolveUIDs(names []string, last map[string]int, lookup func(name string) (int, error)) (uids map[string]int, missing []string) {
	uids = map[string]int{}
	for _, name := range names {
		uid, err := lookup(name)
		if err != nil {
			missing = append(missing, name)
			uid = last[name]
		}
		if uid != 0 {
			uids[name] = uid
		}
	}
	return uids, missing
}

// uidList is the UIDs of the selected apps, in the config's order, then the
// recovered ones.
func (c Config) uidList() []int {
	var uids []int
	for _, name := range c.Apps {
		if uid := c.AppUIDs[name]; uid != 0 {
			uids = append(uids, uid)
		}
	}
	return append(uids, c.RecoveredUIDs...)
}
