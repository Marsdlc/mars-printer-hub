package user

import (
	"net/http"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
)

// Register 注册用户接口。
func (s *Service) Register(router *api.Router) {
	router.Public("GET /api/user/system-initialized", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.initialized(r.Context())
	})
	router.Public("POST /api/user/setup-admin", func(w http.ResponseWriter, r *http.Request) (any, error) {
		body, err := api.Bind[registerRequest](w, r)
		if err != nil {
			return nil, err
		}
		return s.setupAdmin(r.Context(), w, body)
	})
	router.Public("POST /api/user/register", func(w http.ResponseWriter, r *http.Request) (any, error) {
		body, err := api.Bind[registerRequest](w, r)
		if err != nil {
			return nil, err
		}
		return s.respond(s.register(r.Context(), body))
	})
	router.Public("POST /api/user/login", func(w http.ResponseWriter, r *http.Request) (any, error) {
		body, err := api.Bind[loginRequest](w, r)
		if err != nil {
			return nil, err
		}
		return s.loginByPassword(r.Context(), w, body)
	})
	router.Handle("POST /api/user/logout", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return true, s.sessions.Logout(w, r)
	})
	router.Handle("GET /api/user/current", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.respond(s.Current(r.Context()))
	})
	router.Handle("PUT /api/user/update", func(w http.ResponseWriter, r *http.Request) (any, error) {
		body, err := api.Bind[updateRequest](w, r)
		if err != nil {
			return nil, err
		}
		return s.respond(s.update(r.Context(), body))
	})
	router.Handle("PUT /api/user/bambu-region", func(w http.ResponseWriter, r *http.Request) (any, error) {
		body, err := api.Bind[regionRequest](w, r)
		if err != nil {
			return nil, err
		}
		return body, s.updateRegion(r.Context(), *body.BambuRegion)
	})
	router.Handle("PUT /api/user/change-password", func(w http.ResponseWriter, r *http.Request) (any, error) {
		body, err := api.Bind[changePasswordRequest](w, r)
		if err != nil {
			return nil, err
		}
		if err := s.changePassword(r.Context(), body); err != nil {
			return nil, err
		}
		return true, s.sessions.Logout(w, r)
	})
	router.Handle("GET /api/user/admin/list", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if err := s.RequireAdminIntranet(r.Context()); err != nil {
			return nil, err
		}
		return s.list(r.Context())
	})
	router.Handle("PUT /api/user/admin/reset-password", func(w http.ResponseWriter, r *http.Request) (any, error) {
		body, err := api.Bind[resetPasswordRequest](w, r)
		if err != nil {
			return nil, err
		}
		if err := s.RequireAdminIntranet(r.Context()); err != nil {
			return nil, err
		}
		return true, s.resetPassword(r.Context(), body)
	})
	router.Handle("PUT /api/user/admin/ban", func(w http.ResponseWriter, r *http.Request) (any, error) {
		body, err := api.Bind[banRequest](w, r)
		if err != nil {
			return nil, err
		}
		if err := s.RequireAdminIntranet(r.Context()); err != nil {
			return nil, err
		}
		return true, s.ban(r.Context(), body)
	})
	router.Handle("PUT /api/user/admin/unban", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		id, err := api.QueryID(r, "userId")
		if err != nil {
			return nil, err
		}
		if err := s.RequireAdminIntranet(r.Context()); err != nil {
			return nil, err
		}
		return true, s.unban(r.Context(), id)
	})
}

func (s *Service) respond(user *User, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return s.view(user), nil
}
