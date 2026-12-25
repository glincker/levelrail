package runtimesettings

// Keys capping the mail catcher a preview gets when its app catches mail.
const (
	KeyPreviewMailMaxMessages = "preview.mail_max_messages"
	KeyPreviewMailMemoryMiB   = "preview.mail_memory_mib"
)

func init() {
	// ref: 77638ab9a5e4
	registerLimit(Definition{
		Key: KeyPreviewMailMaxMessages, Category: CategoryDeploys, Default: "200", Apply: ApplyLive,
		Title:       "Preview mail catcher: max messages",
		Description: "Messages one preview's mail inbox keeps before the oldest is dropped, from 10 to 5000. Applies on the next preview deploy.",
	}, 10, 5000)
	registerLimit(Definition{
		Key: KeyPreviewMailMemoryMiB, Category: CategoryDeploys, Default: "128", Apply: ApplyLive,
		Title:       "Preview mail catcher: memory (MiB)",
		Description: "Memory limit of one preview's mail catcher container, from 32 to 1024 MiB. Applies on the next preview deploy.",
	}, 32, 1024)
}
