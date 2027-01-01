package mcptools

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerNotificationTools(server *mcp.Server, client *apiclient.Client) {
	addTool(server, &mcp.Tool{
		Name:        "list_notification_channels",
		Description: "Notification channels. Rules and deploy targets attach by channel_id.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, []apiclient.NotificationChannelResource, error) {
		channels, err := client.ListNotificationChannels(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("list notification channels: %w", err)
		}
		return nil, channels, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "list_notification_deliveries",
		Description: "A channel's send history, newest first, with success and error.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in notificationDeliveriesInput) (*mcp.CallToolResult, []apiclient.NotificationDeliveryResource, error) {
		deliveries, err := client.ListNotificationDeliveries(ctx, in.ID, in.Limit)
		if err != nil {
			return nil, nil, fmt.Errorf("list notification deliveries for channel %q: %w", in.ID, err)
		}
		return nil, deliveries, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "list_deploy_notify_targets",
		Description: "Deploy notification targets, disabled included: channel_id, notify_url, kind.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in appNameInput) (*mcp.CallToolResult, []apiclient.DeployNotifyTargetResource, error) {
		targets, err := client.ListDeployNotifyTargets(ctx, in.Name)
		if err != nil {
			return nil, nil, fmt.Errorf("list deploy notify targets for app %q: %w", in.Name, err)
		}
		return nil, targets, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "test_notification_channel",
		Description: "Send a real test message to a saved channel.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in testChannelInput) (*mcp.CallToolResult, notificationActionOutput, error) {
		if err := client.TestExistingNotificationChannel(ctx, in.ID); err != nil {
			// A transport error quotes the full URL, which can carry a token.
			return nil, notificationActionOutput{}, fmt.Errorf("test notification channel %q: %s", in.ID, urlPattern.ReplaceAllStringFunc(err.Error(), hostOnly))
		}
		return nil, notificationActionOutput{ChannelID: in.ID, Status: "sent"}, nil
	})

	addTool(server, &mcp.Tool{
		Name:        "retry_notification_delivery",
		Description: "Retry one failed delivery from list_notification_deliveries.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in retryDeliveryInput) (*mcp.CallToolResult, notificationActionOutput, error) {
		if err := client.RetryNotificationDelivery(ctx, in.ID, in.DeliveryID); err != nil {
			return nil, notificationActionOutput{}, fmt.Errorf("retry delivery %q: %s", in.DeliveryID, urlPattern.ReplaceAllStringFunc(err.Error(), hostOnly))
		}
		return nil, notificationActionOutput{ChannelID: in.ID, DeliveryID: in.DeliveryID, Status: "retried"}, nil
	})
}

type testChannelInput struct {
	ID string `json:"id" jsonschema:"the notification channel's id"`
}

type retryDeliveryInput struct {
	ID         string `json:"id" jsonschema:"the notification channel's id"`
	DeliveryID string `json:"delivery_id"`
}

type notificationActionOutput struct {
	ChannelID  string `json:"channel_id"`
	DeliveryID string `json:"delivery_id,omitempty"`
	Status     string `json:"status"`
}

type notificationDeliveriesInput struct {
	ID    string `json:"id" jsonschema:"the notification channel's id"`
	Limit int    `json:"limit,omitempty" jsonschema:"max rows"`
}
