package runtimesettings

import (
	"fmt"

	"github.com/glincker/levelrail/internal/lazyre"
)

var blockListName = lazyre.New(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

// Keys for the mail delivery view, its checks and its watch.
const (
	KeyMailDeliveryQueueLimit    = "mail.delivery_queue_limit"
	KeyMailDeliveryCheckDomains  = "mail.delivery_check_domains"
	KeyMailDeliveryConnect       = "mail.delivery_connect_timeout_seconds"
	KeyMailDeliveryCheckCooldown = "mail.delivery_check_cooldown_seconds"
	KeyMailDeliveryRetryWindow   = "mail.delivery_retry_window_minutes"
	KeyMailDeliveryWatch         = "mail.delivery_watch_minutes"
	KeyMailDeliveryStuck         = "mail.delivery_stuck_minutes"
	KeyMailDeliveryBlockLists    = "mail.delivery_block_lists"
)

func init() {
	// ref: c0d5f31917cb
	registerLimit(Definition{
		Key: KeyMailDeliveryQueueLimit, Category: CategoryNetworking, Default: "200", Env: "APP_MAIL_DELIVERY_QUEUE_LIMIT", Apply: ApplyLive,
		Title:       "Mail delivery: messages read",
		Description: "Most queued messages, oldest first, read and grouped by cause. Also the most messages one retry or give up may change. From 10 to 2000.",
	}, 10, 2000)
	registerLimit(Definition{
		Key: KeyMailDeliveryCheckDomains, Category: CategoryNetworking, Default: "5", Env: "APP_MAIL_DELIVERY_CHECK_DOMAINS", Apply: ApplyLive,
		Title:       "Mail delivery: domains checked",
		Description: "Most sending domains whose DNS records one delivery check reads. From 1 to 50.",
	}, 1, 50)
	registerLimit(Definition{
		Key: KeyMailDeliveryConnect, Category: CategoryNetworking, Default: "5", Env: "APP_MAIL_DELIVERY_CONNECT_TIMEOUT_SECONDS", Apply: ApplyLive,
		Title:       "Mail delivery: port 25 timeout",
		Description: "Seconds the port 25 test waits for the receiving mail server. From 1 to 30.",
	}, 1, 30)
	registerLimit(Definition{
		Key: KeyMailDeliveryCheckCooldown, Category: CategoryNetworking, Default: "30", Env: "APP_MAIL_DELIVERY_CHECK_COOLDOWN_SECONDS", Apply: ApplyLive,
		Title:       "Mail delivery: time between checks",
		Description: "A delivery check asked for again within this many seconds returns the last result. From 5 to 3600.",
	}, 5, 3600)
	registerLimit(Definition{
		Key: KeyMailDeliveryRetryWindow, Category: CategoryNetworking, Default: "15", Env: "APP_MAIL_DELIVERY_RETRY_WINDOW_MINUTES", Apply: ApplyLive,
		Title:       "Mail delivery: time between retries",
		Description: "Minutes before the same cause can be sent again. Trying too often makes receivers trust the server less. From 1 to 1440.",
	}, 1, 1440)
	registerLimit(Definition{
		Key: KeyMailDeliveryWatch, Category: CategoryNetworking, Default: "30", Env: "APP_MAIL_DELIVERY_WATCH_MINUTES", Apply: ApplyLive,
		Title:       "Mail delivery: watch",
		Description: "Minutes between background checks of the queue and the mail DNS records. 0 turns the watch off. From 0 to 1440.",
	}, 0, 1440)
	registerLimit(Definition{
		Key: KeyMailDeliveryStuck, Category: CategoryNetworking, Default: "60", Env: "APP_MAIL_DELIVERY_STUCK_MINUTES", Apply: ApplyLive,
		Title:       "Mail delivery: stuck after",
		Description: "Minutes a failing message may wait before it is shown under needs attention. From 5 to 10080.",
	}, 5, 10080)
	Register(Definition{
		Key: KeyMailDeliveryBlockLists, Category: CategoryNetworking, Kind: KindStringList, Default: "", Env: "APP_MAIL_DELIVERY_BLOCK_LISTS", Apply: ApplyLive,
		Title:       "Mail delivery: block lists",
		Description: "DNS block lists asked about the mail server's address, such as zen.spamhaus.org. Empty means none is asked. Check the terms of each list first.",
		CheckItem: func(item string) error {
			if !blockListName.MatchString(item) {
				return fmt.Errorf("block list %q is not a lower case host name", item)
			}
			return nil
		},
	})
}
