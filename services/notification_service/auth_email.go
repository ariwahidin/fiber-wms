package notification_service

import (
	"fiber-app/models/report_mailer"
	"html"
)

func SendPasswordResetEmail(config report_mailer.EmailConfig, recipient, resetLink string) error {
	link := html.EscapeString(resetLink)
	body := `<div style="font-family:Arial,Helvetica,sans-serif;color:#1f2937;line-height:1.6;max-width:600px;margin:0 auto">` +
		`<p>Hello,</p>` +
		`<p>We received a request to reset the password for your WMS account. Use the secure link below to choose a new password.</p>` +
		`<p style="margin:28px 0"><a href="` + link + `" style="display:inline-block;padding:12px 20px;background:#1459a6;color:#ffffff;text-decoration:none;border-radius:6px;font-weight:600">Reset your password</a></p>` +
		`<p>For your security, this link can be used once and expires in 20 minutes.</p>` +
		`<p>If you did not request a password reset, no action is needed. Your password will remain unchanged. If you have concerns, contact your WMS administrator.</p>` +
		`<p>Regards,<br>WMS Security Team</p>` +
		`</div>`
	return sendEmailPlain(config, []string{recipient}, nil, "Reset your WMS password", body)
}
