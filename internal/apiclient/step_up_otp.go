package apiclient

import "context"

// StepUpOTPHeader carries an authenticator code for critical hub writes made without a dashboard session.
const StepUpOTPHeader = "X-Levelrail-Step-Up-OTP"

// StepUpRequiredCode is the error code a critical write answers with when it needs a code.
const StepUpRequiredCode = "step_up_required"

type stepUpOTPCtx struct{}

// WithStepUpOTP makes requests sent with the returned context carry the step-up code header.
func WithStepUpOTP(ctx context.Context, code string) context.Context {
	// ref: 065798382719
	if code == "" {
		return ctx
	}
	return context.WithValue(ctx, stepUpOTPCtx{}, code)
}

func stepUpOTPFrom(ctx context.Context) string {
	v, _ := ctx.Value(stepUpOTPCtx{}).(string)
	return v
}
