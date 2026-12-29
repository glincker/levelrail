package attention

import "github.com/glincker/levelrail/internal/apiclient"

// FeedCommand is the CLI next step for one feed item, or "" when there is none.
func FeedCommand(f apiclient.AttentionFeedItem) string { return commandFor(fromFeed(f)) }

// ref: 9059d61bc93d
