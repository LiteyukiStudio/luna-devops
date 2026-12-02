package notificationapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/notification"
	"github.com/LiteyukiStudio/devops/internal/platformmail"
	"github.com/gin-gonic/gin"
)

type PlatformMailSettingsInput struct {
	PersonalEmailCooldownSeconds *int   `json:"personalEmailCooldownSeconds" binding:"required"`
	Host                         string `json:"host"`
	Security                     string `json:"security"`
	Username                     string `json:"username"`
	Password                     string `json:"password"`
	FromAddress                  string `json:"fromAddress"`
	FromName                     string `json:"fromName"`
	Port                         int    `json:"port"`
}

type platformMailTestInput struct {
	Recipient string `json:"recipient" binding:"required"`
}

type PlatformMailSettingsResponse struct {
	Host                         string `json:"host"`
	Security                     string `json:"security"`
	Username                     string `json:"username"`
	FromAddress                  string `json:"fromAddress"`
	FromName                     string `json:"fromName"`
	Port                         int    `json:"port"`
	PersonalEmailCooldownSeconds int    `json:"personalEmailCooldownSeconds"`
	PasswordSet                  bool   `json:"passwordSet"`
}

func (h *Handler) GetPlatformMailSettings(ctx *gin.Context) {
	if !h.host.RequirePlatformAdmin(ctx) {
		return
	}
	settings, err := platformmail.Get(ctx.Request.Context(), h.host.DBFor(ctx))
	if err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "mail.settings_load_failed", err.Error())
		return
	}
	ctx.JSON(http.StatusOK, PlatformMailSettingsResponseFor(settings))
}

func (h *Handler) UpdatePlatformMailSettings(ctx *gin.Context) {
	if !h.host.RequirePlatformAdmin(ctx) {
		return
	}
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	var input PlatformMailSettingsInput
	if !bindJSON(ctx, &input) {
		return
	}
	existing, err := platformmail.Get(ctx.Request.Context(), h.host.DBFor(ctx))
	if err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "mail.settings_load_failed", err.Error())
		return
	}
	settings, password := PlatformMailSettingsFromInput(existing, input)
	if err := platformmail.Validate(settings, password != ""); err != nil {
		writeErrorCode(ctx, http.StatusBadRequest, "mail.settings_invalid", err.Error())
		return
	}
	if password != "" {
		settings.PasswordRef = h.host.Secrets().StoreContext(
			ctx.Request.Context(),
			password,
			user.ID,
			"platform_mail_settings:"+platformmail.SettingsID+":password",
		)
		if settings.PasswordRef == "" {
			writeErrorCode(ctx, http.StatusInternalServerError, "mail.secret_store_failed", "failed to store SMTP password")
			return
		}
	}
	settings, err = platformmail.Save(ctx.Request.Context(), h.host.DBFor(ctx), settings)
	if err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "mail.settings_update_failed", err.Error())
		return
	}
	h.host.AuditWithContext(user.ID, "mail.settings.update", settings.ID, true, "mail settings updated", ctx.Request.Context())
	ctx.JSON(http.StatusOK, PlatformMailSettingsResponseFor(settings))
}

func (h *Handler) TestPlatformMailSettings(ctx *gin.Context) {
	if !h.host.RequirePlatformAdmin(ctx) {
		return
	}
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	var input platformMailTestInput
	if !bindJSON(ctx, &input) {
		return
	}
	recipient, err := h.host.NormalizeRegistrationEmail(input.Recipient)
	if err != nil {
		writeErrorCode(ctx, http.StatusBadRequest, "mail.recipient_invalid", err.Error())
		return
	}
	message, err := notification.RenderEventEmail(notification.TestEvent(time.Now()), user.Language, notification.DefaultTimeZone)
	if err != nil {
		message = notification.RenderedMessage{
			Subject: "Luna DevOps test email",
			Body:    "This test email confirms that the Luna DevOps platform mail service is configured correctly.",
		}
	}
	_, err = platformmail.Send(ctx.Request.Context(), h.host.DBFor(ctx), h.host.Secrets(), recipient, message)
	if err != nil {
		h.host.AuditWithContext(user.ID, "mail.settings.test", platformmail.SettingsID, false, err.Error(), ctx.Request.Context())
		writeErrorCode(ctx, http.StatusBadGateway, "mail.test_failed", err.Error())
		return
	}
	h.host.AuditWithContext(user.ID, "mail.settings.test", platformmail.SettingsID, true, "", ctx.Request.Context())
	ctx.JSON(http.StatusOK, gin.H{"status": "ok"})
}

func PlatformMailSettingsFromInput(existing model.PlatformMailSettings, input PlatformMailSettingsInput) (model.PlatformMailSettings, string) {
	settings := existing
	settings.Host = input.Host
	settings.Port = input.Port
	settings.Security = input.Security
	settings.Username = input.Username
	settings.FromAddress = input.FromAddress
	settings.FromName = input.FromName
	if input.PersonalEmailCooldownSeconds != nil {
		settings.PersonalEmailCooldownSeconds = *input.PersonalEmailCooldownSeconds
	}
	return platformmail.Normalize(settings), strings.TrimSpace(input.Password)
}

func PlatformMailSettingsResponseFor(settings model.PlatformMailSettings) PlatformMailSettingsResponse {
	settings = platformmail.Normalize(settings)
	return PlatformMailSettingsResponse{
		Host:                         settings.Host,
		Port:                         settings.Port,
		Security:                     settings.Security,
		Username:                     settings.Username,
		PasswordSet:                  settings.PasswordRef != "",
		FromAddress:                  settings.FromAddress,
		FromName:                     settings.FromName,
		PersonalEmailCooldownSeconds: settings.PersonalEmailCooldownSeconds,
	}
}
