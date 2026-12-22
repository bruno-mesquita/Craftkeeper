package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bruno-mesquita/Craftkeeper/internal/domain"
)

// Game server images, by the names domain.ImageFor gives them, each pinned by the digest of its
// multi-arch index. Pulling by digest makes the content verified by the daemon; the tags are
// informational.
type gameImage struct {
	repo, tag, digest string
	dataDir           string   // where the server directory is mounted
	entrypoint, cmd   []string // what the container runs
}

func (i gameImage) ref() string { return i.repo + "@" + i.digest }

// javaImage is an itzg/minecraft-server image (release 2026.11.0), one per Java runtime.
// Digests read from Docker Hub on 2026-11-17.
func javaImage(tag, digest string) gameImage {
	return gameImage{repo: "itzg/minecraft-server", tag: tag, digest: digest, dataDir: "/data",
		entrypoint: []string{"/bin/sh", "-c"}, cmd: []string{serverEntrypoint}}
}

// pumpkinImage is an official Pumpkin release. It keeps everything in its working directory.
func pumpkinImage(tag, digest string) gameImage {
	return gameImage{repo: "ghcr.io/pumpkin-mc/pumpkin", tag: tag, digest: digest, dataDir: "/pumpkin",
		entrypoint: []string{"pumpkin"}, cmd: []string{}}
}

var gameImages = map[string]gameImage{
	domain.Java8:  javaImage("2026.11.0-java8", "sha256:91c8edad666c51ce0148022931dac327c973e6d8084cddb0e9090e2c60622f9c"),
	domain.Java17: javaImage("2026.11.0-java17", "sha256:35f069ed801f4b14655acb52fdb7745dccfe69399867f57608ae4136a32c3c9e"),
	domain.Java21: javaImage("2026.11.0-java21", "sha256:5fbaa7d1eb8d5575cd009c247f872d1fd6b5cd0f096e8ea173648cd4e43d52d4"),
	domain.Java25: javaImage("2026.11.0", "sha256:8d5080d8dcd0a2629c2e4f248678373a337a40537ad6ef2857c7dbcda6e3eadd"),
	// Digest read from ghcr.io on 2026-12-22.
	domain.PumpkinImage("0.3.0"): pumpkinImage("0.3.0_26.4-26.70", "sha256:5f3f8de8da4222d34e6fa2f217b5e93cf7e421248feab449b32ffa3005ea9aa5"),
}

// imageFor returns the pinned image with the given name.
func imageFor(name string) (gameImage, error) {
	img, ok := gameImages[name]
	if !ok {
		return gameImage{}, fmt.Errorf("docker: unknown game image %q", name)
	}
	return img, nil
}

// Fixed container policy.
const (
	gamePort           = "25565/tcp"
	gameBindIP         = "0.0.0.0"
	stopTimeoutSeconds = 60
	pidsLimit          = 2048
	containerPrefix    = "craftkeeper-"

	stopCallTimeout = (stopTimeoutSeconds + 15) * time.Second
	pullTimeout     = 10 * time.Minute
	maxPullStream   = 64 << 20
	maxInspectBytes = 256 << 10
)

// Runtime manages game server containers. Every method maps to one allowlisted Engine API
// endpoint, and every operation on an existing container first checks that the container
// carries the managed label and the expected server ID label.
type Runtime struct {
	client   *Client
	user     string // uid:gid the game process runs as, so its files belong to the panel
	pullLock sync.Mutex
}

// NewRuntime runs containers as uid:gid (the panel's own user in production).
func NewRuntime(c *Client, uid, gid int) *Runtime {
	return &Runtime{client: c, user: fmt.Sprintf("%d:%d", uid, gid)}
}

// EnsureImage pulls a pinned game image unless the daemon already has it.
func (r *Runtime) EnsureImage(ctx context.Context, name string) error {
	img, err := imageFor(name)
	if err != nil {
		return err
	}
	r.pullLock.Lock()
	defer r.pullLock.Unlock()

	_, err = r.client.call(ctx, http.MethodGet, "/images/"+img.ref()+"/json", nil, defaultTimeout, 0, nil)
	var apiErr *apiError
	if err == nil {
		return nil
	}
	if !errors.As(err, &apiErr) || apiErr.status != http.StatusNotFound {
		return mapError("inspect image", err)
	}
	return r.pull(ctx, img)
}

// pull streams POST /images/create until EOF. Docker reports failures inside the stream
// (HTTP status stays 200), so every message is checked for an error.
func (r *Runtime) pull(ctx context.Context, img gameImage) error {
	ctx, cancel := context.WithTimeout(ctx, pullTimeout)
	defer cancel()
	q := url.Values{"fromImage": {img.repo}, "tag": {img.digest}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://docker"+apiVersion+"/images/create?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	resp, err := r.client.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: pull image: %v", domain.ErrDockerUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return mapError("pull image", readAPIError(resp))
	}
	dec := json.NewDecoder(io.LimitReader(resp.Body, maxPullStream))
	for {
		var msg struct {
			Error string `json:"error"`
		}
		if err := dec.Decode(&msg); err == io.EOF {
			return nil
		} else if err != nil {
			return fmt.Errorf("%w: pull image: %v", domain.ErrDockerFailed, err)
		}
		if msg.Error != "" {
			return fmt.Errorf("%w: pull image: %s", domain.ErrDockerFailed, msg.Error)
		}
	}
}

type portBinding struct {
	HostIP   string `json:"HostIp"`
	HostPort string `json:"HostPort"`
}

type createRequest struct {
	Image        string              `json:"Image"`
	Entrypoint   []string            `json:"Entrypoint"`
	Cmd          []string            `json:"Cmd"`
	User         string              `json:"User"`
	Env          []string            `json:"Env"`
	Labels       map[string]string   `json:"Labels"`
	ExposedPorts map[string]struct{} `json:"ExposedPorts"`
	OpenStdin    bool                `json:"OpenStdin"`
	StopTimeout  int                 `json:"StopTimeout"`
	HostConfig   hostConfig          `json:"HostConfig"`
}

// serverEntrypoint preserves the itzg launcher for ordinary servers. A configured modpack
// uses its first start for a one-shot install, then its selected script for later starts.
// When the installer and startup script are the same file it runs only once, as the launcher.
// Both scripts run inside the already constrained, non-root server container.
// A pause marker (domain.PausedFile) left by a container that stopped while its game was
// frozen is removed first: the game always starts running.
const serverEntrypoint = `rm -f /data/.paused
if [ -f /data/.craftkeeper-modpack ]; then
  exec 3< /data/.craftkeeper-modpack
  IFS= read -r installer <&3
  IFS= read -r launcher <&3
  exec 3<&-
  cd /data || exit 1
  if [ ! -f /data/.craftkeeper-modpack-installed ] && [ "$installer" = "$launcher" ]; then
    touch /data/.craftkeeper-modpack-installed
  elif [ ! -f /data/.craftkeeper-modpack-installed ]; then
    echo '[Craftkeeper] Installing modpack with '"$installer"
    installer_dir=${installer%/*}; installer_name=${installer##*/}
    [ "$installer_dir" = "$installer" ] && installer_dir=.
    cd "/data/$installer_dir" || exit 1
    /bin/bash "./$installer_name"
    result=$?
    if [ "$result" -ne 0 ]; then
      echo "[Craftkeeper] Installer exited with status $result. Stop this server before retrying installation."
      while :; do sleep 3600; done
    fi
    touch /data/.craftkeeper-modpack-installed
    echo '[Craftkeeper] Installation complete. Starting the modpack.'
  fi
  echo '[Craftkeeper] Starting modpack with '"$launcher"
  launcher_dir=${launcher%/*}; launcher_name=${launcher##*/}
  [ "$launcher_dir" = "$launcher" ] && launcher_dir=.
  cd "/data/$launcher_dir" || exit 1
  exec /bin/bash "./$launcher_name"
fi
exec /start "$@"`

type hostConfig struct {
	Binds         []string                 `json:"Binds"`
	PortBindings  map[string][]portBinding `json:"PortBindings"`
	Memory        int64                    `json:"Memory"`
	MemorySwap    int64                    `json:"MemorySwap"`
	NanoCPUs      int64                    `json:"NanoCpus"`
	PidsLimit     int64                    `json:"PidsLimit"`
	CapDrop       []string                 `json:"CapDrop"`
	CapAdd        []string                 `json:"CapAdd"`
	SecurityOpt   []string                 `json:"SecurityOpt"`
	LogConfig     logConfig                `json:"LogConfig"`
	RestartPolicy struct {
		Name string `json:"Name"`
	} `json:"RestartPolicy"`
}

type logConfig struct {
	Type   string            `json:"Type"`
	Config map[string]string `json:"Config"`
}

// Create creates (does not start) the container of a server and returns its ID.
func (r *Runtime) Create(ctx context.Context, spec domain.ContainerSpec) (string, error) {
	if !domain.ValidServerID(spec.ServerID) {
		return "", fmt.Errorf("docker: invalid server id %q", spec.ServerID)
	}
	if !filepath.IsAbs(spec.DataDir) || strings.Contains(spec.DataDir, ":") {
		return "", fmt.Errorf("docker: invalid data dir %q", spec.DataDir)
	}
	if spec.Port < 1 || spec.Port > 65535 {
		return "", fmt.Errorf("docker: invalid port %d", spec.Port)
	}
	img, err := imageFor(spec.Image)
	if err != nil {
		return "", err
	}

	body := createRequest{
		Image:      img.ref(),
		Entrypoint: img.entrypoint,
		Cmd:        img.cmd,
		User:       r.user,
		Env:        spec.Env,
		Labels: map[string]string{
			LabelManaged:  managedLabelValue,
			LabelServerID: spec.ServerID,
			LabelGame:     spec.Game,
		},
		ExposedPorts: map[string]struct{}{gamePort: {}},
		OpenStdin:    true, // the console (phase 4) attaches to stdin without recreating the container
		StopTimeout:  stopTimeoutSeconds,
		HostConfig: hostConfig{
			Binds:        []string{spec.DataDir + ":" + img.dataDir},
			PortBindings: map[string][]portBinding{gamePort: {{HostIP: gameBindIP, HostPort: strconv.Itoa(spec.Port)}}},
			PidsLimit:    pidsLimit,
			CapDrop:      []string{"ALL"},
			SecurityOpt:  []string{"no-new-privileges"},
			LogConfig:    logConfig{Type: "json-file", Config: map[string]string{"max-size": "10m", "max-file": "3"}},
		},
	}
	if spec.AutoPause {
		// The image's wake-up listener (knockd) sniffs the game port. It gets raw sockets from
		// its file capability, which needs NET_RAW in the bounding set and is ignored under
		// no-new-privileges. Everything else of the fixed policy stays.
		body.HostConfig.CapAdd = []string{"NET_RAW"}
		body.HostConfig.SecurityOpt = []string{}
	}
	body.HostConfig.Memory, body.HostConfig.MemorySwap, body.HostConfig.NanoCPUs = limits(spec.MemoryMB, spec.CPUMillicores)
	body.HostConfig.RestartPolicy.Name = "unless-stopped"

	var out struct {
		ID string `json:"Id"`
	}
	name := url.Values{"name": {ContainerName(spec.ServerID)}}.Encode()
	if _, err := r.client.call(ctx, http.MethodPost, "/containers/create?"+name, body, defaultTimeout, maxErrorBytes, &out); err != nil {
		return "", mapError("create container", err)
	}
	if !validContainerID(out.ID) {
		return "", fmt.Errorf("%w: create container: invalid id in response", domain.ErrDockerFailed)
	}
	return out.ID, nil
}

// ContainerName is the Docker name of a server's container.
func ContainerName(serverID string) string { return containerPrefix + strings.ToLower(serverID) }

// limits converts server limits to Engine API values. Swap equals memory: no swap at all.
func limits(memoryMB, cpuMillicores int) (memory, swap, nanoCPUs int64) {
	memory = int64(memoryMB) << 20
	return memory, memory, int64(cpuMillicores) * 1_000_000
}

type inspectResponse struct {
	ID           string `json:"Id"`
	Name         string `json:"Name"` // "/<name>"
	RestartCount int    `json:"RestartCount"`
	State        struct {
		Status string `json:"Status"`
		Health *struct {
			Status string `json:"Status"`
		} `json:"Health"`
	} `json:"State"`
	Config struct {
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
}

// ownedBy checks that the inspected container is id and belongs to serverID.
func (x *inspectResponse) ownedBy(id, serverID string) error {
	if owner, ok := managedBy(x.Config.Labels); x.ID != id || !ok || owner != serverID {
		return fmt.Errorf("%w: container %s, server %s", domain.ErrNotManaged, id, serverID)
	}
	return nil
}

// Inspect returns the state of a server's container after checking that it belongs to it.
func (r *Runtime) Inspect(ctx context.Context, id, serverID string) (domain.ContainerState, error) {
	if !validContainerID(id) {
		return domain.ContainerState{}, domain.ErrContainerMissing
	}
	var x inspectResponse
	if _, err := r.client.call(ctx, http.MethodGet, "/containers/"+id+"/json", nil, defaultTimeout, maxInspectBytes, &x); err != nil {
		return domain.ContainerState{}, mapError("inspect container", err)
	}
	if err := x.ownedBy(id, serverID); err != nil {
		return domain.ContainerState{}, err
	}
	st := domain.ContainerState{ID: id, ServerID: serverID, State: x.State.Status, RestartCount: x.RestartCount}
	if x.State.Health != nil {
		st.Health = x.State.Health.Status
	}
	return st, nil
}

// States lists the state of every managed container.
func (r *Runtime) States(ctx context.Context) ([]domain.ContainerState, error) {
	list, err := r.client.listManaged(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.ContainerState, 0, len(list))
	for _, c := range list {
		serverID, _ := managedBy(c.Labels)
		st := domain.ContainerState{ID: c.ID, ServerID: serverID, State: c.State}
		// The list endpoint has no health field; its documented Status text carries it.
		if strings.Contains(c.Status, "(health: starting)") {
			st.Health = "starting"
		}
		out = append(out, st)
	}
	return out, nil
}

func (r *Runtime) Start(ctx context.Context, id, serverID string) error {
	return r.action(ctx, id, serverID, "start", "/start", defaultTimeout, 0)
}

// Stop asks the game to stop (SIGTERM: the itzg images turn it into a "stop" command, Pumpkin
// handles it itself; both save the world) and kills it after the stop timeout.
func (r *Runtime) Stop(ctx context.Context, id, serverID string) error {
	return r.action(ctx, id, serverID, "stop", "/stop?t="+strconv.Itoa(stopTimeoutSeconds), stopCallTimeout, 0)
}

func (r *Runtime) Restart(ctx context.Context, id, serverID string) error {
	return r.action(ctx, id, serverID, "restart", "/restart?t="+strconv.Itoa(stopTimeoutSeconds), stopCallTimeout, 0)
}

// Kill sends SIGKILL. Killing a container that is not running (409) is not an error.
func (r *Runtime) Kill(ctx context.Context, id, serverID string) error {
	return r.action(ctx, id, serverID, "kill", "/kill", defaultTimeout, http.StatusConflict)
}

// Remove force-removes the container (its volumes are bind mounts and are kept).
// A container that no longer exists is not an error.
func (r *Runtime) Remove(ctx context.Context, id, serverID string) error {
	if _, err := r.Inspect(ctx, id, serverID); errors.Is(err, domain.ErrContainerMissing) {
		return nil
	} else if err != nil {
		return err
	}
	_, err := r.client.call(ctx, http.MethodDelete, "/containers/"+id+"?force=true", nil, stopCallTimeout, 0, nil)
	if err = mapError("remove container", err); errors.Is(err, domain.ErrContainerMissing) {
		return nil
	}
	return err
}

// replacedSuffix marks a server's previous container while a new one replaces it.
const replacedSuffix = "-replaced"

// RenameReplaced gives a server's container its normal name, or the "-replaced" name that
// frees the normal one for a new container (and back, to undo). Already having the wanted
// name is not an error.
func (r *Runtime) RenameReplaced(ctx context.Context, id, serverID string, replaced bool) error {
	if !validContainerID(id) {
		return domain.ErrContainerMissing
	}
	var x inspectResponse
	if _, err := r.client.call(ctx, http.MethodGet, "/containers/"+id+"/json", nil, defaultTimeout, maxInspectBytes, &x); err != nil {
		return mapError("inspect container", err)
	}
	if err := x.ownedBy(id, serverID); err != nil {
		return err
	}
	name := ContainerName(serverID)
	if replaced {
		name += replacedSuffix
	}
	if strings.TrimPrefix(x.Name, "/") == name {
		return nil
	}
	q := url.Values{"name": {name}}.Encode()
	_, err := r.client.call(ctx, http.MethodPost, "/containers/"+id+"/rename?"+q, nil, defaultTimeout, 0, nil)
	return mapError("rename container", err)
}

// UpdateLimits changes memory and CPU limits in place.
func (r *Runtime) UpdateLimits(ctx context.Context, id, serverID string, memoryMB, cpuMillicores int) error {
	if _, err := r.Inspect(ctx, id, serverID); err != nil {
		return err
	}
	var body struct {
		Memory     int64 `json:"Memory"`
		MemorySwap int64 `json:"MemorySwap"`
		NanoCPUs   int64 `json:"NanoCpus"`
	}
	body.Memory, body.MemorySwap, body.NanoCPUs = limits(memoryMB, cpuMillicores)
	_, err := r.client.call(ctx, http.MethodPost, "/containers/"+id+"/update", body, defaultTimeout, maxErrorBytes, &struct{}{})
	return mapError("update container", err)
}

// action checks ownership, then POSTs to /containers/{id}{suffix}. okStatus, when not
// zero, is an error status that means the container is already in the wanted state.
func (r *Runtime) action(ctx context.Context, id, serverID, op, suffix string, timeout time.Duration, okStatus int) error {
	if _, err := r.Inspect(ctx, id, serverID); err != nil {
		return err
	}
	_, err := r.client.call(ctx, http.MethodPost, "/containers/"+id+suffix, nil, timeout, 0, nil)
	var apiErr *apiError
	if okStatus != 0 && errors.As(err, &apiErr) && apiErr.status == okStatus {
		return nil
	}
	return mapError(op+" container", err)
}

// mapError translates daemon errors to domain errors. Messages from the daemon are kept for
// the logs; the HTTP layer never returns them to clients.
func mapError(op string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, domain.ErrDockerUnavailable) {
		return err
	}
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		msg := strings.ToLower(apiErr.message)
		switch {
		case apiErr.status == http.StatusNotFound && strings.Contains(msg, "container"):
			return fmt.Errorf("%w: %s: %s", domain.ErrContainerMissing, op, apiErr.message)
		case strings.Contains(msg, "port is already allocated") || strings.Contains(msg, "address already in use"):
			return fmt.Errorf("%w: %s: %s", domain.ErrPortInUse, op, apiErr.message)
		}
	}
	return fmt.Errorf("%w: %s: %v", domain.ErrDockerFailed, op, err)
}
