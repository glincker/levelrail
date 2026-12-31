// Package nlquery turns a question about a database into one read-only SQL
// statement. The AI provider sees table and column names, column types and the
// question, never row values, and the statement is returned, never executed.
package nlquery

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/ai"
	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/untrusted"
)

// Answer reasons the decider does not produce.
const (
	ReasonProviderError = "provider_error"
	ReasonNoAnswer      = "no_answer"
	ReasonRefused       = "refused"
)

// Settings are the live runtime settings that gate and bound a question.
type Settings struct {
	Enabled          bool
	MaxTables        int
	MaxColumns       int
	MaxQuestionChars int
	Timeout          time.Duration
	PerUserPerMinute int
}

// Store holds the per-database opt in. *store.DB satisfies it.
type Store interface {
	GetDatabaseAsk(ctx context.Context, name string) (store.DatabaseAsk, error)
	SetDatabaseAsk(ctx context.Context, a store.DatabaseAsk) error
}

// choiceReporter is implemented by a resolver that can name its active model, as *ai.Vault does.
type choiceReporter interface {
	Settings(ctx context.Context) (ai.AssistantSettings, error)
}

// Status is what a user needs to know before asking.
type Status struct {
	Enabled          bool
	DatabaseEnabled  bool
	Configured       bool
	Provider         string
	Model            string
	MaxQuestionChars int
}

// Request is one question about one database. Schema is called only after the
// decider has allowed the question.
type Request struct {
	Database   string
	Question   string
	Dialect    dbviewer.Dialect
	SchemaRows int
	Schema     func(context.Context) ([]dbviewer.SchemaNode, error)
}

// Answer is the outcome; SQL is set only when Reason is core.DatabaseAskRun.
type Answer struct {
	Reason    string
	SQL       string
	Message   string
	Provider  string
	Tables    int
	Truncated bool
}

// Service answers questions.
type Service struct {
	store    Store
	resolver ai.ProviderResolver
	settings func(context.Context) Settings
	usage    ai.UsageStore
	budget   int64
	brand    string
	logger   *slog.Logger
	now      func() time.Time
}

// New builds a Service; brandName names the platform in the prompt.
func New(st Store, resolver ai.ProviderResolver, settings func(context.Context) Settings, brandName string, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{store: st, resolver: resolver, settings: settings, brand: brandName, logger: logger, now: time.Now}
}

// WithUsage meters every provider call and honors the assistant's monthly token budget.
func (s *Service) WithUsage(u ai.UsageStore, monthlyBudget int64) *Service {
	s.usage, s.budget = u, monthlyBudget
	return s
}

// PerUserPerMinute is the live per-caller rate limit.
func (s *Service) PerUserPerMinute(ctx context.Context) int {
	return s.settings(ctx).PerUserPerMinute
}

// Status reports both switches and the provider a question would go to.
func (s *Service) Status(ctx context.Context, database string) (Status, error) {
	st := s.settings(ctx)
	row, err := s.store.GetDatabaseAsk(ctx, database)
	if err != nil {
		return Status{}, err
	}
	out := Status{Enabled: st.Enabled, DatabaseEnabled: row.Enabled, Configured: s.configured(ctx), MaxQuestionChars: st.MaxQuestionChars}
	if r, ok := s.resolver.(choiceReporter); ok {
		if c, err := r.Settings(ctx); err == nil && c.Active != nil {
			out.Provider, out.Model = c.Active.Provider, c.Active.Model
		}
	}
	return out, nil
}

// SetDatabase turns one database's opt in on or off.
func (s *Service) SetDatabase(ctx context.Context, database string, enabled bool, by string) error {
	return s.store.SetDatabaseAsk(ctx, store.DatabaseAsk{DatabaseName: database, Enabled: enabled, UpdatedBy: by, UpdatedAt: s.now().UTC()})
}

// Ask returns an error only for a store or schema failure; everything the
// provider does wrong is an Answer without SQL.
func (s *Service) Ask(ctx context.Context, req Request) (Answer, error) {
	st := s.settings(ctx)
	row, err := s.store.GetDatabaseAsk(ctx, req.Database)
	if err != nil {
		return Answer{}, err
	}
	question := strings.TrimSpace(req.Question)
	facts := core.DatabaseAskFacts{
		Enabled: st.Enabled, DatabaseEnabled: row.Enabled, SQLEngine: req.Dialect != "",
		QuestionChars: utf8.RuneCountInString(question), MaxQuestionChars: st.MaxQuestionChars,
	}
	if st.Enabled && row.Enabled {
		facts.ProviderConfigured = s.configured(ctx)
		facts.OverBudget = s.overBudget(ctx)
	}
	plan := core.DatabaseAsks().DecideDatabaseAsk(facts)
	if !plan.Run {
		return Answer{Reason: plan.Reason, Message: refusalMessage(plan.Reason, st)}, nil
	}

	nodes, err := req.Schema(ctx)
	if err != nil {
		return Answer{}, fmt.Errorf("nlquery: load schema: %w", err)
	}
	total := 0
	for _, n := range nodes {
		total += len(n.Tables)
	}
	tables, cut := Reduce(nodes, question, st.MaxTables, st.MaxColumns)
	text, blockCut := prompt(tables, question, untrusted.LimitsFromEnv())
	out := Answer{Tables: len(tables), Truncated: cut || blockCut || (req.SchemaRows > 0 && total >= req.SchemaRows)}
	return s.complete(ctx, req, st.Timeout, text, out), nil
}

func (s *Service) complete(ctx context.Context, req Request, timeout time.Duration, text string, out Answer) Answer {
	fail := func(reason, msg string) Answer {
		out.Reason, out.Message = reason, msg
		return out
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	chain, err := s.resolver.Chain(ctx)
	if err != nil {
		return fail(ReasonProviderError, ai.DescribeError(err).Message)
	}
	ctx = ai.WithAttemptObserver(ctx, func(a ai.Attempt) {
		out.Provider = a.Provider
		s.record(ctx, req.Database, a)
	})
	res, err := chain.Complete(ctx, ai.ChatRequest{
		System:   systemPrompt(s.brand, req.Dialect),
		Messages: []ai.Message{{Role: ai.RoleUser, Content: []ai.ContentBlock{{Type: ai.ContentBlockText, Text: text}}}},
	}, nil)
	if errors.Is(err, context.DeadlineExceeded) {
		return fail(ReasonProviderError, "the AI provider did not answer in time")
	}
	if err != nil {
		return fail(ReasonProviderError, ai.DescribeError(err).Message)
	}
	sql, err := extract(req.Dialect, res.Text)
	if errors.Is(err, errNoStatement) {
		return fail(ReasonNoAnswer, "the AI provider could not write a query for this question")
	}
	if err != nil {
		return fail(ReasonRefused, "the AI reply was not a single read-only statement, so it was discarded")
	}
	out.Reason, out.SQL = core.DatabaseAskRun, sql
	return out
}

func refusalMessage(reason string, st Settings) string {
	switch reason {
	case core.DatabaseAskDisabled:
		return "asking in plain language is turned off for this instance"
	case core.DatabaseAskDatabaseOff:
		return "asking in plain language is turned off for this database"
	case core.DatabaseAskNoProvider:
		return "no AI provider is configured"
	case core.DatabaseAskUnsupported:
		return "this database engine has no SQL console"
	case core.DatabaseAskEmpty:
		return "enter a question"
	case core.DatabaseAskTooLong:
		return fmt.Sprintf("the question is longer than %d characters", st.MaxQuestionChars)
	case core.DatabaseAskOverBudget:
		return "the monthly AI token budget is used up"
	}
	return "the question was not sent"
}

func (s *Service) configured(ctx context.Context) bool {
	if s.resolver == nil {
		return false
	}
	ok, err := s.resolver.Configured(ctx)
	return err == nil && ok
}

// overBudget fails closed: an unreadable usage total blocks a metered call.
func (s *Service) overBudget(ctx context.Context) bool {
	if s.usage == nil || s.budget <= 0 {
		return false
	}
	n := s.now().UTC()
	used, err := s.usage.SumAITokensSince(ctx, time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		s.logger.Warn("nlquery: read token usage failed", slog.String("error", err.Error()))
		return true
	}
	return used >= s.budget
}

func (s *Service) record(ctx context.Context, database string, a ai.Attempt) {
	if s.usage == nil {
		return
	}
	rec := store.AIUsageRecord{
		SessionID: "database-ask:" + database, CreatedAt: s.now().UTC(), Provider: a.Provider, Model: a.Model,
		PromptTokens: a.Usage.PromptTokens, CompletionTokens: a.Usage.CompletionTokens,
		LatencyMS: int(a.Latency.Milliseconds()), ErrorClass: string(a.ErrorClass),
	}
	if err := s.usage.RecordAIUsage(context.WithoutCancel(ctx), rec); err != nil {
		s.logger.Warn("nlquery: record usage failed", slog.String("database", database), slog.String("error", err.Error()))
	}
}
