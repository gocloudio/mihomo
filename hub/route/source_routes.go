package route

import (
	"net/netip"

	"github.com/metacubex/mihomo/tunnel"

	"github.com/metacubex/chi"
	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"
)

func sourceRouteAddress(r *http.Request) (netip.Addr, bool) {
	source, err := netip.ParseAddr(chi.URLParam(r, "source"))
	return source, err == nil && source.IsValid()
}

// updateSourceRoute 通过 PUT 设置来源 IP 绑定，通过 DELETE 幂等删除绑定。
func updateSourceRoute(w http.ResponseWriter, r *http.Request) {
	source, ok := sourceRouteAddress(r)
	if !ok {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError("Invalid source IP"))
		return
	}
	if r.Method == http.MethodDelete {
		tunnel.DeleteSourceRoute(source)
		render.NoContent(w, r)
		return
	}
	var req struct {
		Proxy string `json:"proxy"`
	}
	if err := render.DecodeJSON(r.Body, &req); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		return
	}
	if err := tunnel.SetSourceRoute(source, req.Proxy); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		return
	}
	render.NoContent(w, r)
}

func updateSourceRouteIPWO(w http.ResponseWriter, r *http.Request) {
	source, ok := sourceRouteAddress(r)
	if !ok {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError("Invalid source IP"))
		return
	}
	var req struct {
		SID  string `json:"sid"`
		Time int    `json:"time"`
	}
	if err := render.DecodeJSON(r.Body, &req); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		return
	}
	if err := tunnel.SetSourceRouteIPWO(source, req.SID, req.Time); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		return
	}
	render.NoContent(w, r)
}
