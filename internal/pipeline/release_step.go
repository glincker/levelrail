package pipeline

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// ReleaseRequest is one release step with its expressions resolved.
type ReleaseRequest struct {
	App string
	Tag string
	// SHA is the run's commit: publishing the draft tags it, an existing tag must point at it.
	SHA  string
	Name string
	// Notes replaces the notes made from the commits since the previous release.
	Notes      string
	Prerelease bool
}

const maxReleaseTag = 128

var releaseTagRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+/-]*$`)

// ValidReleaseTag accepts the tag names git accepts that also need no quoting anywhere.
func ValidReleaseTag(tag string) bool {
	return len(tag) <= maxReleaseTag && releaseTagRe.MatchString(tag) &&
		!strings.Contains(tag, "..") && !strings.Contains(tag, "//") && !strings.Contains(tag, "/.") &&
		!strings.HasSuffix(tag, "/") && !strings.HasSuffix(tag, ".") && !strings.HasSuffix(tag, ".lock")
}

// releasePublishRefusal answers an option that asks for more than a draft, "" for any other.
func releasePublishRefusal(key, value string) string {
	if key == "publish" || (key == "draft" && value != "true") {
		return "the release step only creates a draft, a person publishes it on GitHub; remove with." + key
	}
	return ""
}

func checkReleaseWith(with map[string]string) string {
	for k, v := range with {
		if msg := releasePublishRefusal(k, v); msg != "" {
			return msg
		}
		switch k {
		case "tag":
			if !strings.Contains(v, "${{") && !ValidReleaseTag(v) {
				return "with.tag is not a valid tag name"
			}
		case "name", "notes", "draft":
		case "prerelease":
			if v != "true" && v != "false" {
				return "with.prerelease must be true or false"
			}
		default:
			return fmt.Sprintf("release does not take with.%s (known: tag, name, notes, draft, prerelease)", k)
		}
	}
	return ""
}

func (jr *jobRun) execReleaseStep(ctx context.Context, k int, step Step) error {
	ops := jr.e.cfg.Ops
	if ops == nil {
		return errors.New("release steps are not configured on this control plane")
	}
	if untrustedRun(jr.run) {
		return errors.New("release steps do not run for pull request or held runs")
	}
	sc, err := jr.stepScope(ctx, step)
	if err != nil {
		return err
	}
	with := make(map[string]string, len(step.With))
	for key, v := range step.With {
		if with[key], err = Interpolate(v, sc); err != nil {
			return err
		}
		// A pipeline saved before drafts were the only choice can still ask to publish.
		if msg := releasePublishRefusal(key, with[key]); msg != "" {
			return errors.New(msg)
		}
	}
	tag := with["tag"]
	if tag == "" && strings.HasPrefix(jr.run.Ref, "refs/tags/") {
		tag = strings.TrimPrefix(jr.run.Ref, "refs/tags/")
	}
	if tag == "" {
		return errors.New("this run was not started by a tag, set with.tag")
	}
	if !ValidReleaseTag(tag) || jr.mask.mask(tag) != tag {
		return errors.New("with.tag is not a valid tag name")
	}
	if jr.run.CommitSHA == "" {
		return errors.New("this run has no commit to release")
	}
	pre, _ := strconv.ParseBool(with["prerelease"])
	// The release becomes public once published, so secret values never reach it.
	link, err := ops.DraftRelease(ctx, ReleaseRequest{
		App: jr.run.AppName, Tag: tag, SHA: jr.run.CommitSHA, Name: jr.mask.mask(with["name"]), Notes: jr.mask.mask(with["notes"]), Prerelease: pre,
	}, func(line string) { jr.sink.Line(k, "stdout", line) })
	if err != nil {
		return fmt.Errorf("release %s: %w", tag, err)
	}
	for name, v := range map[string]string{"release_tag": tag, "release_url": link} {
		jr.setOutput(name, v)
		if step.ID != "" {
			jr.setOutput("steps."+step.ID+"."+name, v)
		}
	}
	return nil
}
