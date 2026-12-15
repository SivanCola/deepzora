package service

import "strings"

func projectNodeSessionKey(node ProjectNode) string {
	if node.Session != nil && strings.TrimSpace(node.Session.SessionID) != "" {
		hostID := strings.TrimSpace(node.Session.HostID)
		if hostID == "" {
			hostID = localDesktopHostID
		}
		return "ref\x00" + hostID + "\x00" + strings.TrimSpace(node.Session.SessionID)
	}

	if path := strings.TrimSpace(node.SessionPath); path != "" {
		return "path\x00" + path
	}
	return "topic\x00" + firstNonEmpty(strings.TrimSpace(node.TopicID), strings.TrimSpace(node.Key))
}
