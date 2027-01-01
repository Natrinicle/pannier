package catalog

import (
	"path/filepath"

	"pannier.dev/internal/config"
)

type ApplyIn struct {
	DataDir, PasswordFile, IngestAccessFile, IngestSecretFile, EngineBinary string
}

// Apply remaps a catalog cell onto this host. Host paths stay as recorded.
func Apply(snap CellSnapshot, in ApplyIn) (config.File, error) {
	f := snap.Cell
	f.Engine = snap.Engine
	f.DataDir = in.DataDir
	f.Listen = "127.0.0.1:3477"
	f.Schedule = snap.Schedule
	f.Selection = snap.Selection
	f.Dumps = snap.Dumps
	f.Satchels = nil
	f.LocalRepo.Path = filepath.Join(in.DataDir, "repo")
	f.LocalRepo.PasswordFile = in.PasswordFile
	f.LocalRepo.KopiaConfig = filepath.Join(in.DataDir, "kopia.config")
	f.LocalRepo.Binary = in.EngineBinary
	remotes := make([]config.Remote, len(f.Remotes))
	copy(remotes, f.Remotes)
	for i := range remotes {
		remotes[i].MaintenanceCreds = nil
		remotes[i].IngestCreds = &config.Creds{
			AccessKeyFile: in.IngestAccessFile,
			SecretKeyFile: in.IngestSecretFile,
		}
	}
	f.Remotes = remotes
	if err := f.ValidateCell(); err != nil {
		return config.File{}, err
	}
	return f, nil
}
