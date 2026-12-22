package servers

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/bruno-mesquita/Craftkeeper/internal/domain"
)

func TestCreatePumpkin(t *testing.T) {
	e := newEnv(t)
	in := validInput("Pumpkin")
	in.Loader, in.Version = domain.LoaderPumpkin, "26.4"
	v, err := e.create(context.Background(), in, e.actor)
	if err != nil {
		t.Fatal(err)
	}
	spec := e.rt.specs[v.ContainerID]
	if v.LoaderVersion != "0.3.0" || spec.Image != "pumpkin-0.3.0" || len(spec.Env) != 0 || e.rt.pulled[0] != spec.Image {
		t.Fatalf("server %+v, spec %+v", v.Server, spec)
	}
	b, err := os.ReadFile(filepath.Join(e.dir, v.ID, "pumpkin.toml"))
	if err != nil {
		t.Fatal(err)
	}
	sw, _ := domain.SoftwareFor(v.Loader)
	if max, ok := sw.Config.Get(string(b), domain.SettingMaxPlayers); !ok || max != "20" {
		t.Errorf("max players = %q, %v", max, ok)
	}
	if _, err := os.Stat(filepath.Join(e.dir, v.ID, domain.ModpackSupportedFile)); err == nil {
		t.Error("Pumpkin has no modpack launcher")
	}
}

func TestPumpkinRunsNoModpack(t *testing.T) {
	e := newEnv(t)
	in := packInput("Pack", domain.ModpackRef{Source: domain.ModpackSourceModrinth, ProjectID: "AAAAAAAA", VersionID: "BBBBBBBB"})
	in.Loader, in.Version = domain.LoaderPumpkin, "26.4"
	if _, err := e.svc.Create(context.Background(), in, e.actor); err != domain.ErrModpackUnsupported {
		t.Fatalf("err = %v", err)
	}
}
