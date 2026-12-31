package main

import (
	"strings"
	"testing"
)

// The cases follow web/src/components/backups/bucketPaste.test.ts.
func TestParseBucketURL(t *testing.T) {
	for text, want := range map[string]bucketURL{
		"s3://logs/nightly":                            {"aws", "aws", "", "logs", ""},
		"https://logs.s3.eu-west-1.amazonaws.com/a":    {"aws", "aws", "", "logs", "eu-west-1"},
		"s3.amazonaws.com/logs":                        {"aws", "aws", "", "logs", ""},
		"https://acc.r2.cloudflarestorage.com/logs":    {"r2", "r2", "https://acc.r2.cloudflarestorage.com", "logs", "auto"},
		"https://s3.us-west-004.backblazeb2.com/logs":  {"b2", "custom", "https://s3.us-west-004.backblazeb2.com", "logs", "us-west-004"},
		"https://logs.nyc3.cdn.digitaloceanspaces.com": {"spaces", "custom", "https://nyc3.digitaloceanspaces.com", "logs", "nyc3"},
		"http://minio.lan:9000/logs":                   {"minio", "custom", "http://minio.lan:9000", "logs", ""},
	} {
		if got, err := parseBucketURL(text); err != nil || got != want {
			t.Errorf("parseBucketURL(%q) = %+v, %v, want %+v", text, got, err, want)
		}
	}
	for _, text := range []string{"", "logs", "https://s3.example.com/logs", "https://s3.amazonaws.com.evil.test/logs",
		"https://key:secret@logs.s3.amazonaws.com", "ftp://logs.s3.amazonaws.com", "https://s3.amazonaws.com/a", "s3://", "two words"} {
		if got, err := parseBucketURL(text); err == nil || strings.Contains(err.Error(), "secret@") {
			t.Errorf("parseBucketURL(%q) = %+v, %v, want a refusal that does not repeat it", text, got, err)
		}
	}
}

func TestBucketURLFill(t *testing.T) {
	read, err := parseBucketURL("s3://logs")
	if err != nil {
		t.Fatal(err)
	}
	var provider, endpoint, bucket, region string
	if assumed, err := read.fill(&provider, &endpoint, &bucket, &region); err != nil || !assumed || provider != "aws" || bucket != "logs" || region != "us-east-1" {
		t.Errorf("fill = %q %q %q %q, %v", provider, endpoint, bucket, region, assumed)
	}
	bucket = "other"
	if _, err := read.fill(&provider, &endpoint, &bucket, &region); err == nil {
		t.Error("a flag that says another bucket must be an error")
	}
}

func TestReadBucketAddress_SaysWhenTheRegionIsAssumed(t *testing.T) {
	const assumedNote = "(not in the address, pass --region if it is elsewhere)"
	for _, tc := range []struct {
		address, region, wantRegion, wantEndpoint string
		assumed                                   bool
	}{
		{"s3.wasabisys.com/logs", "", "us-east-1", "https://s3.wasabisys.com", true},
		{"s3.wasabisys.com/logs", "eu-central-1", "eu-central-1", "https://s3.eu-central-1.wasabisys.com", false},
		{"http://minio.lan:9000/logs", "", "us-east-1", "http://minio.lan:9000", true},
		{"https://logs.s3.eu-west-1.amazonaws.com", "", "eu-west-1", "", false},
	} {
		var provider, endpoint, bucket, name string
		region := tc.region
		var said strings.Builder
		err := readBucketAddress("storage add", []string{tc.address}, storagePresetOf, &said, &provider, &endpoint, &bucket, &region, &name)
		if err != nil || region != tc.wantRegion || endpoint != tc.wantEndpoint || name != "logs" || strings.Contains(said.String(), assumedNote) != tc.assumed {
			t.Errorf("%s: region %q, endpoint %q, said %q, %v", tc.address, region, endpoint, said.String(), err)
		}
	}
}

func TestParseBucketURL_Credentials(t *testing.T) {
	for _, text := range []string{"s3://AKID:s3cret@logs/x", "s3://AKID:s3/cret@logs/x", "https://AKID:s3cret@logs.s3.amazonaws.com"} {
		_, err := parseBucketURL(text)
		if err == nil || !strings.Contains(err.Error(), "--secret-access-key") || strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "s3/cret") || strings.Contains(err.Error(), "AKID") {
			t.Errorf("parseBucketURL(%q) = %v, want advice to remove the key without repeating it", text, err)
		}
	}
	if _, err := parseBucketURL("s3://logs/user@example"); err != nil {
		t.Errorf("an @ in the path is not a key: %v", err)
	}
}
