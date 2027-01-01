package config

import (
	"errors"
	"fmt"
	"strings"

	"pannier.dev/internal/engine"
)

const (
	RoleHouse = "house"
	HouseName = "house"
)

var (
	ErrTenantSatchelsRetired = errors.New("tenant copies are retired; this cell bags the house selection to one destination")
	ErrTooManyRemotes        = errors.New("one off-side destination")
)

// Satchel is the house packing: selection plus the engine repo plus the
// single off-side destination. The type remains so bags still record
// satchel "house" and restore uses RepoFor.
type Satchel struct {
	Name        string    `yaml:"name" json:"name"`
	Role        string    `yaml:"role,omitempty" json:"role,omitempty"`
	LocalRepo   LocalRepo `yaml:"localRepo" json:"localRepo"`
	Remotes     []Remote  `yaml:"remotes,omitempty" json:"remotes,omitempty"`
	Selection   Selection `yaml:"selection" json:"selection"`
	Dumps       []Dump    `yaml:"dumps,omitempty" json:"dumps,omitempty"`
	SelfInclude *bool     `yaml:"selfInclude,omitempty" json:"selfInclude,omitempty"`
}

func (s Satchel) IsHouse() bool {
	return true
}

// IncludeControlPlane is etcd + kubeadm files. The house bag gets it
// when Kubernetes is on and Control Plane is checked. Namespace filters
// still share this engine and do not strip etcd.
func (s Selection) IncludeControlPlane() bool {
	return s.K8s && s.ControlPlane
}

func (f File) House() Satchel {
	return Satchel{
		Name:      HouseName,
		Role:      RoleHouse,
		LocalRepo: f.LocalRepo,
		Remotes:   f.Remotes,
		Selection: f.Selection,
		Dumps:     f.Dumps,
	}
}

// AllSatchels is the house packing only. Tenant copies are retired.
func (f File) AllSatchels() []Satchel {
	return []Satchel{f.House()}
}

func (f File) SatchelNamed(name string) (Satchel, bool) {
	if name == "" || name == HouseName {
		return f.House(), true
	}
	return Satchel{}, false
}

func (f File) RepoFor(name string) engine.Repo {
	return f.Repo()
}

func (s Satchel) Apply(base File) File {
	cfg := base
	cfg.Role = RoleHouse
	cfg.Satchels = nil
	if s.LocalRepo.Path != "" {
		cfg.LocalRepo = s.LocalRepo
	}
	if s.Remotes != nil {
		cfg.Remotes = s.Remotes
	}
	NormalizeRemotes(cfg.Remotes)
	cfg.Selection = s.Selection
	cfg.Dumps = s.Dumps
	if s.SelfInclude != nil {
		cfg.SelfInclude = *s.SelfInclude
	}
	return cfg
}

func (s Satchel) Validate() error {
	if strings.TrimSpace(s.Name) == "" {
		return errors.New("satchel name required")
	}
	return nil
}

func (f File) ValidateSatchels() error {
	if len(f.Satchels) == 0 {
		return nil
	}
	return fmt.Errorf("%w (%d listed)", ErrTenantSatchelsRetired, len(f.Satchels))
}

func (f File) ValidateDestination() error {
	if len(f.Remotes) > 1 {
		return fmt.Errorf("%w (got %d remotes)", ErrTooManyRemotes, len(f.Remotes))
	}
	return nil
}
