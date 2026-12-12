// Package tools implements REImdall's MCP tools. All tools are read-only:
// database access goes through the read roles of one profile, plus REI3's /status.
package tools

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"reimdall/config"
	"reimdall/versionpkg"
)

// Deps is shared by all tools.
type Deps struct {
	Cfg      *config.Config
	Packages map[string]*versionpkg.Package // by feature release

	mu    sync.Mutex
	pools map[string]*pgxpool.Pool // by instance/profile
	gates map[string]gateEntry     // by instance, cached for gateTTL
	watch *watcher                 // change control (changes.go)

	modelMu  sync.Mutex                   // guards the model caches below
	modelGen map[string]int               // by instance; bumped when the watcher sees a Builder change
	graphs   map[string]cached[*appGraph] // application graph (graph.go)
	refIdx   map[string]cached[*refIndex] // reference index (refindex.go)
}

func NewDeps(cfg *config.Config, pkgs map[string]*versionpkg.Package) *Deps {
	return &Deps{Cfg: cfg, Packages: pkgs, pools: map[string]*pgxpool.Pool{}, gates: map[string]gateEntry{}, watch: newWatcher(),
		modelGen: map[string]int{}, graphs: map[string]cached[*appGraph]{}, refIdx: map[string]cached[*refIndex]{}}
}

// modelTTL bounds the age of data derived from the REI3 model; a Builder change detected by the
// watcher invalidates it earlier (modelChanged).
const modelTTL = time.Minute

// cached is one entry of a model cache: the value, the model generation it was built from, and when.
type cached[T any] struct {
	v   T
	gen int
	at  time.Time
}

// modelChanged invalidates every model cache of an instance.
func (d *Deps) modelChanged(instance string) {
	d.modelMu.Lock()
	d.modelGen[instance]++
	d.modelMu.Unlock()
}

// fromModelCache returns the entry of instance from m while it is current, otherwise loads and stores it.
// The generation is taken before loading, so a change during the load leaves the new entry stale.
func fromModelCache[T any](d *Deps, m map[string]cached[T], instance string, load func() (T, error)) (T, error) {
	d.modelMu.Lock()
	c, ok := m[instance]
	gen := d.modelGen[instance]
	d.modelMu.Unlock()
	if ok && c.gen == gen && time.Since(c.at) < modelTTL {
		return c.v, nil
	}
	v, err := load()
	if err != nil {
		return v, err
	}
	d.modelMu.Lock()
	m[instance] = cached[T]{v: v, gen: gen, at: time.Now()}
	d.modelMu.Unlock()
	return v, nil
}

// Pool returns a small connection pool for one instance and profile.
func (d *Deps) Pool(ctx context.Context, instance, profile string) (*pgxpool.Pool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	key := instance + "/" + profile
	if p, ok := d.pools[key]; ok {
		return p, nil
	}
	in, err := d.Cfg.Instance(instance)
	if err != nil {
		return nil, err
	}
	cs, err := in.ConnString(profile)
	if err != nil {
		return nil, err
	}
	pc, err := pgxpool.ParseConfig(cs + " pool_max_conns=2")
	if err != nil {
		return nil, err
	}
	p, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return nil, err
	}
	d.pools[key] = p
	return p, nil
}

func (d *Deps) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, p := range d.pools {
		p.Close()
	}
}

// Status is REI3's unauthenticated /status response (handler/status_show).
type Status struct {
	BuilderMode     bool   `json:"builderMode"`
	MaintenanceMode bool   `json:"maintenanceMode"`
	LicenseActive   bool   `json:"licenseActive"`
	LicenseUsed     bool   `json:"licenseUsed"`
	Version         string `json:"version"`
	VersionBuild    int    `json:"versionBuild"`
}

func (d *Deps) FetchStatus(ctx context.Context, instance string) (*Status, error) {
	in, err := d.Cfg.Instance(instance)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: in.StatusSkipVerify}, // self-signed REI3 certs on dev
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, in.StatusURL, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("/status: HTTP %d", res.StatusCode)
	}
	var s Status
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&s); err != nil {
		return nil, fmt.Errorf("/status: %w", err)
	}
	return &s, nil
}
