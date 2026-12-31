package api

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/domaindoctor"
	"github.com/glincker/levelrail/internal/fixit"
)

const (
	envDomainRegistrationWarnDays  = "APP_DOMAIN_REGISTRATION_WARN_DAYS"
	idDomainRegistration           = "domain.registration"
	domainRegistrationTitle        = "Domain registration"
	domainRegistrationRegistrarFix = "Renew the domain at its registrar, or turn on auto renewal there."
)

// registrationSource is the expiry lookup that can say why it failed. *dnszones.RDAP satisfies it.
type registrationSource interface {
	ExpirationReason(ctx context.Context, domain string) (time.Time, error)
}

// addRegistrationCheck appends the registrar expiry to a user-run diagnose.
// An unknown date is reported as unavailable with its reason and no attention.
func (rt *Router) addRegistrationCheck(ctx context.Context, rep *domaindoctor.Report, emit func(domaindoctor.Check)) {
	// ref: acb7cfd76769
	src, ok := rt.registrarLookup().(registrationSource)
	if !ok {
		return
	}
	name, err := publicsuffix.EffectiveTLDPlusOne(strings.TrimPrefix(rep.Domain, "*."))
	if err != nil {
		return
	}
	var check domaindoctor.Check
	if expires, err := src.ExpirationReason(ctx, name); err != nil {
		check = domaindoctor.Check{ID: idDomainRegistration, Title: domainRegistrationTitle, State: domaindoctor.StateUnavailable, Tier: domaindoctor.TierSoon,
			Detail: fmt.Sprintf("could not check registration date of %s: %v", name, err)}
	} else {
		check = registrationCheck(name, expires, time.Now(), envInt(envDomainRegistrationWarnDays, alerting.DefaultRegistrationExpiryDays))
	}
	rep.Checks = append(rep.Checks, check)
	if check.State == domaindoctor.StateWarn && rep.Status == domaindoctor.StatusHealthy {
		rep.Status = domaindoctor.StatusWarnings
	}
	if emit != nil {
		emit(check)
	}
}

func registrationCheck(name string, expires, now time.Time, warnDays int) domaindoctor.Check {
	days := int(math.Floor(expires.Sub(now).Hours() / 24))
	c := domaindoctor.Check{ID: idDomainRegistration, Title: domainRegistrationTitle, State: domaindoctor.StatePass, Tier: domaindoctor.TierSoon,
		Detail: fmt.Sprintf("registration of %s ends in %d days (%s)", name, days, expires.UTC().Format(time.DateOnly))}
	if days < 0 {
		c.Detail = fmt.Sprintf("registration of %s ended on %s", name, expires.UTC().Format(time.DateOnly))
	}
	if days < warnDays {
		c.State, c.Cause = domaindoctor.StateWarn, c.Detail
		c.Fix = &domaindoctor.Fix{Summary: domainRegistrationRegistrarFix, Kind: fixit.KindManual}
	}
	return c
}
