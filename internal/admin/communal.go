package admin

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/javded-itres/mikrollm/internal/store"
)

func (u *UI) communalPage(w http.ResponseWriter, r *http.Request) {
	settings, err := u.st.(*store.Store).CommunalSettings()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	users, err := u.st.(*store.Store).CommunalUsers()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	u.render(w, r, "communal", map[string]any{
		"Title": "Коммунальный хаб", "Nav": "communal", "Settings": settings, "Users": users,
	})
}

func (u *UI) saveCommunal(w http.ResponseWriter, r *http.Request) {
	st := u.st.(*store.Store)
	current, _ := st.CommunalSettings()
	port, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("smtp_port")))
	pass := r.FormValue("smtp_pass")
	if pass == "" {
		pass = current.SMTPPass
	}
	err := st.SaveCommunalSettings(store.CommunalSettings{
		Enabled:   r.FormValue("enabled") == "1",
		PublicURL: r.FormValue("public_url"),
		SMTPHost:  r.FormValue("smtp_host"),
		SMTPPort:  port,
		SMTPUser:  r.FormValue("smtp_user"),
		SMTPPass:  pass,
		SMTPFrom:  r.FormValue("smtp_from"),
	})
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	http.Redirect(w, r, "/admin/communal", http.StatusFound)
}

func (u *UI) communalBlock(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := u.st.(*store.Store).SetCommunalBlocked(id, r.FormValue("blocked") == "1"); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	http.Redirect(w, r, "/admin/communal", http.StatusFound)
}

func (u *UI) communalDelete(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := u.st.(*store.Store).DeleteCommunalUser(id); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	http.Redirect(w, r, "/admin/communal", http.StatusFound)
}
