package mcp_test

import (
	"os"
	"testing"

	"github.com/GravionLabs/partition/internal/store/storetest"
)

func TestMain(m *testing.M) { os.Exit(storetest.Run(m)) }
