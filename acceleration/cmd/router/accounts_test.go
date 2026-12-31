package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/config"
)

type AccountsCLISuite struct {
	suite.Suite
}

func TestAccountsCLISuite(t *testing.T) {
	suite.Run(t, new(AccountsCLISuite))
}

func (s *AccountsCLISuite) TestAccountsCheckReportsRedactedReadinessAndNeverPrintsSecrets() {
	s.T().Setenv("CLI_TEST_GEN_KEY", "sk-never-leak-this-secret-token")

	dir := s.T().TempDir()
	accountsPath := filepath.Join(dir, "accounts.yaml")
	routingPath := filepath.Join(dir, "router.yaml")

	s.Require().NoError(os.WriteFile(accountsPath, []byte(`
revision: cli-test-v1
accounts:
  openai_general_us:
    provider: openai
    service: openai
    auth:
      type: api_key
      api_key_env: CLI_TEST_GEN_KEY
    allowed_uses: [general]
    handling:
      hipaa: false
      trains_on_data: no
      retention: 30d
profiles:
  openai_llm:
    operation: llm.generate
    regions:
      us:
        accounts: [openai_general_us]
`), 0o600))

	s.Require().NoError(os.WriteFile(routingPath, []byte(`
llm:
  providers:
    - provider: openai
      model: gpt-5-mini
      profiles: openai_llm
      languages: ["*"]
`), 0o600))

	var buf bytes.Buffer
	err := runAccounts([]string{"check", "--file", accountsPath, "--routing", routingPath}, config.Config{}, &buf)
	s.Require().NoError(err)
	out := buf.String()
	s.Contains(out, "cli-test-v1")
	s.Contains(out, "openai_general_us")
	s.Contains(out, "CLI_TEST_GEN_KEY")
	s.NotContains(out, "sk-never-leak-this-secret-token")

	// Unsetting the key causes accounts check to fail non-zero.
	s.T().Setenv("CLI_TEST_GEN_KEY", "")
	buf.Reset()
	err = runAccounts([]string{"check", "--file", accountsPath, "--routing", routingPath}, config.Config{}, &buf)
	s.Require().Error(err)
	s.ErrorContains(err, "failed with 1 issue")
}
