package pipeline

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// LoadBags reads $DATADIR/bags.json. Missing or invalid files return nil.
func LoadBags(dir string) []Bag {
	b, err := os.ReadFile(filepath.Join(dir, "bags.json"))
	if err != nil {
		return nil
	}
	var bags []Bag
	if json.Unmarshal(b, &bags) != nil {
		return nil
	}
	return bags
}

// SaveBags writes $DATADIR/bags.json 0600. Creates dir 0700 if needed.
func SaveBags(dir string, bags []Bag) error {
	if dir == "" {
		return fmt.Errorf("empty data dir")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if bags == nil {
		bags = []Bag{}
	}
	b, err := json.MarshalIndent(bags, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "bags.json"), b, 0o600)
}
