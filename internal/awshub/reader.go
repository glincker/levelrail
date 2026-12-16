// Package awshub is the AWS hub: connect one credential and read region inventory, read-only.
package awshub

import (
	"context"
	"os"
	"strconv"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/route53"
)

// EC2Reader is the read-only slice of the EC2 client the hub uses, so tests can fake it.
type EC2Reader interface {
	DescribeInstances(ctx context.Context, in *ec2.DescribeInstancesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error)
	DescribeSecurityGroups(ctx context.Context, in *ec2.DescribeSecurityGroupsInput, optFns ...func(*ec2.Options)) (*ec2.DescribeSecurityGroupsOutput, error)
	DescribeVpcs(ctx context.Context, in *ec2.DescribeVpcsInput, optFns ...func(*ec2.Options)) (*ec2.DescribeVpcsOutput, error)
}

// Route53Reader is the read-only slice of the Route53 client the hub uses.
type Route53Reader interface {
	ListHostedZones(ctx context.Context, in *route53.ListHostedZonesInput, optFns ...func(*route53.Options)) (*route53.ListHostedZonesOutput, error)
}

// Readers builds the SDK clients for one resolved config; tests replace it with fakes.
type Readers func(cfg aws.Config) (EC2Reader, Route53Reader)

// LiveReaders builds the real SDK clients.
func LiveReaders(cfg aws.Config) (EC2Reader, Route53Reader) {
	// ref: 3eb8592454d2
	return ec2.NewFromConfig(cfg), route53.NewFromConfig(cfg)
}

const (
	envMaxPages     = "APP_AWS_HUB_MAX_PAGES"
	envPageSize     = "APP_AWS_HUB_PAGE_SIZE"
	envCacheTTL     = "APP_AWS_HUB_CACHE_TTL_SECS"
	defaultMaxPages = 20
	defaultPageSize = 200
	defaultCacheTTL = 60
)

func envInt(name string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(name)))
	if err != nil || n <= 0 {
		return def
	}
	return n
}

// MaxPages bounds the paginated SDK calls of one kind read.
func MaxPages() int { return envInt(envMaxPages, defaultMaxPages) }

// PageSize is the rows asked per SDK call, kept inside the API bounds of 5 to 1000.
func PageSize() int { return min(max(envInt(envPageSize, defaultPageSize), 5), 1000) }

// CacheTTLSecs is how long the API serves an inventory list from memory; 0 turns the cache off.
func CacheTTLSecs() int {
	raw := strings.TrimSpace(os.Getenv(envCacheTTL))
	if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
		return n
	}
	return defaultCacheTTL
}
