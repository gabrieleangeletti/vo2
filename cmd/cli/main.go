package main

import (
	"log"
	"log/slog"
	"os"

	"github.com/jmoiron/sqlx"
	"github.com/spf13/cobra"

	"github.com/gabrieleangeletti/vo2/database"
	"github.com/gabrieleangeletti/vo2/internal"
	"github.com/gabrieleangeletti/vo2/store"
)

type config struct {
	DB    *sqlx.DB // For backward compatibility. Should be replaced with `dbStore`.
	store store.Store
}

func (c *config) ensureStore() error {
	if c.store != nil {
		return nil
	}

	db, err := database.NewDB(internal.DefaultDBConfig())
	if err != nil {
		return err
	}

	s, err := store.NewStore(db)
	if err != nil {
		return err
	}

	c.DB = db
	c.store = s

	return nil
}

func newRootCmd(cfg *config) *cobra.Command {
	rootCmd := &cobra.Command{
		Use:   "vo2",
		Short: "vo2 CLI",
		Long:  "vo2 CLI",
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Annotations["skipDBInit"] == "true" {
				return nil
			}
			return cfg.ensureStore()
		},
	}

	rootCmd.AddCommand(newProviderCmd(cfg))
	rootCmd.AddCommand(newActivityCmd(cfg))
	rootCmd.AddCommand(newAnalysisCmd(cfg))

	return rootCmd
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	cfg := &config{}

	rootCmd := newRootCmd(cfg)
	err := rootCmd.Execute()
	if err != nil {
		log.Fatal(err)
	}
}
