package service

func projectTopicLess(left, right ProjectNode, sortMode string, manualOrder bool) bool {
	// The recent-session shortcut is a read-only view across all groups.
	// Rank by activity before pagination, without changing the user's tree.
	if sortMode != "recent" && left.Pinned != right.Pinned {
		return left.Pinned
	}
	if sortMode != "recent" && manualOrder {
		leftRank, rightRank := left.SortOrder, right.SortOrder
		if leftRank < 0 {
			leftRank = int(^uint(0) >> 1)
		}
		if rightRank < 0 {
			rightRank = int(^uint(0) >> 1)
		}
		if leftRank != rightRank {
			return leftRank < rightRank
		}
	}
	leftActivity := projectTopicSortValue(left.CreatedAt, left.LastActivityAt, sortMode)
	rightActivity := projectTopicSortValue(right.CreatedAt, right.LastActivityAt, sortMode)
	if leftActivity != rightActivity {
		return leftActivity > rightActivity
	}
	if left.TopicID != right.TopicID {
		return left.TopicID < right.TopicID
	}
	return left.Key < right.Key
}
