package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsKafka is read only: it shows topics and consumer lag from the broker.
func runAppsKafka(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps kafka", "print the view as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps kafka <name> [flags]\n\nShows the topics and consumer groups (members and total lag) of an app\ndeployed from the Kafka cluster template. Read only.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps kafka", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	result, err := client.AppKafka(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("kafka view for app %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, result, func() { printKafkaView(stdout, result) })
}

func printKafkaView(w io.Writer, v apiclient.KafkaView) {
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	if v.TopicsError != "" {
		_, _ = fmt.Fprintf(tw, "topics unavailable: %s\n", v.TopicsError)
	} else if len(v.Topics) == 0 {
		_, _ = fmt.Fprintln(tw, "no topics")
	} else {
		_, _ = fmt.Fprintln(tw, "TOPIC\tPARTITIONS\tREPLICATION\tIN-SYNC\tUNDER-REPLICATED")
		for _, t := range v.Topics {
			inSync := "yes"
			if t.UnderReplicatedPartitions > 0 {
				inSync = "no"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%d\t%d\t%s\t%t\n", t.Name, t.PartitionCount, t.ReplicationFactor, inSync, t.UnderReplicatedPartitions > 0)
		}
	}
	_, _ = fmt.Fprintln(tw)
	if v.GroupsError != "" {
		_, _ = fmt.Fprintf(tw, "consumer groups unavailable: %s\n", v.GroupsError)
	} else if len(v.Groups) == 0 {
		_, _ = fmt.Fprintln(tw, "no consumer groups")
	} else {
		_, _ = fmt.Fprintln(tw, "GROUP\tMEMBERS\tTOTAL LAG")
		for _, g := range v.Groups {
			lag := fmt.Sprintf("%d", g.TotalLag)
			if g.LagUnknown {
				lag = "unknown"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%d\t%s\n", g.Name, g.Members, lag)
		}
	}
	_ = tw.Flush()
}
