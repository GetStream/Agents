//go:build integration

package api

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
)

// The tests below sync an agent named after the suite's namespace, so its knowledge base is
// the one the suite uploads to and lists.

func (s *KnowledgeFilesSuite) TestASyncListsTheDeclaredFilesTheBaseDoesNotHold() {
	manual := extractFixture(s.T(), "manual.pdf")

	synced := s.syncFiles("v1", s.declared("manual.pdf", manual))

	s.Require().NotNil(synced.KnowledgeFilesToUpload)
	s.Equal([]string{"manual.pdf"}, *synced.KnowledgeFilesToUpload)
	again := s.syncFiles("v1", s.declared("manual.pdf", manual))
	s.False(again.Unchanged, "a sync whose files are not uploaded yet is not done")
	s.Equal([]string{"manual.pdf"}, *again.KnowledgeFilesToUpload)
}

func (s *KnowledgeFilesSuite) TestAFileUploadedWithTheDeclaredContentIsNotListed() {
	manual := extractFixture(s.T(), "manual.pdf")
	s.syncFiles("v1", s.declared("manual.pdf", manual))
	_, sent, _ := s.upload("manual.pdf", manual, "")
	s.settled(sent.Id)

	synced := s.syncFiles("v1", s.declared("manual.pdf", manual))

	s.Require().NotNil(synced.KnowledgeFilesToUpload)
	s.Empty(*synced.KnowledgeFilesToUpload)
	unchanged := s.syncFiles("v1", s.declared("manual.pdf", manual))
	s.True(unchanged.Unchanged)
	s.Require().NotNil(unchanged.KnowledgeFilesToUpload, "a client tells this from a router that does not read knowledge_files")
	s.Empty(*unchanged.KnowledgeFilesToUpload)
	s.Len(s.listed(), 1)
}

func (s *KnowledgeFilesSuite) TestAFileWhoseContentChangedIsListedAgain() {
	manual := extractFixture(s.T(), "manual.pdf")
	_, sent, _ := s.upload("manual.pdf", manual, "")
	s.settled(sent.Id)

	synced := s.syncFiles("v2", s.declared("manual.pdf", extractFixture(s.T(), "scanned.pdf")))

	s.Equal([]string{"manual.pdf"}, *synced.KnowledgeFilesToUpload)
}

func (s *KnowledgeFilesSuite) TestASyncThatNoLongerDeclaresAFileRemovesIt() {
	manual := extractFixture(s.T(), "manual.pdf")
	s.syncFiles("v1", s.declared("manual.pdf", manual))
	_, sent, _ := s.upload("manual.pdf", manual, "")
	s.settled(sent.Id)

	synced := s.syncFiles("v2")

	s.Contains(synced.Changes, SyncChange{Kind: changedKnowledge, Name: "manual.pdf", Action: syncRemoved})
	s.Empty(s.listed())
	s.Zero(s.passagesOf("manual.pdf"))
}

func (s *KnowledgeFilesSuite) TestASyncThatDoesNotSayWhichFilesItHoldsKeepsTheUploadedOnes() {
	_, sent, _ := s.upload("manual.pdf", extractFixture(s.T(), "manual.pdf"), "")
	s.settled(sent.Id)

	synced := s.syncFloor(s.namespace, "v1", map[string]any{
		"knowledge": []map[string]string{{"source": "faq.md", "text": "Open at nine."}},
	})

	s.Nil(synced.KnowledgeFilesToUpload)
	sources := []string{}
	for _, document := range s.listed() {
		sources = append(sources, document.Source)
	}
	s.ElementsMatch([]string{"faq.md", "manual.pdf"}, sources)
}

func (s *KnowledgeFilesSuite) TestTheDeclaredFileUploadedSinceTheLastSyncDoesNotRefuseACheckedSync() {
	manual := extractFixture(s.T(), "manual.pdf")
	s.syncFiles("v1", s.declared("manual.pdf", manual))
	_, sent, _ := s.upload("manual.pdf", manual, "")
	s.settled(sent.Id)

	status, answer := s.serverClient.call(http.MethodPost, "/v1/agents/sync", map[string]any{
		"name": s.namespace, "hash": "v2", "check_changes": true, "instructions": "Be brief.",
		"knowledge_files": []KnowledgeFileDigest{s.declared("manual.pdf", manual)},
	})

	s.Equal(http.StatusOK, status, string(answer))
}

func (s *KnowledgeFilesSuite) TestAnotherFileUploadedUnderADeclaredSourceRefusesACheckedSync() {
	manual := extractFixture(s.T(), "manual.pdf")
	s.syncFiles("v1", s.declared("manual.pdf", manual))
	_, sent, _ := s.upload("manual.pdf", extractFixture(s.T(), "scanned.pdf"), "")
	s.settled(sent.Id)

	status, failure := s.serverClient.failure(http.MethodPost, "/v1/agents/sync", map[string]any{
		"name": s.namespace, "hash": "v2", "check_changes": true,
		"knowledge_files": []KnowledgeFileDigest{s.declared("manual.pdf", manual)},
	})

	s.Equal(http.StatusConflict, status)
	s.Contains(failure, "knowledge manual.pdf")
}

// TestAFileEditedAfterItWasUploadedSyncsAsTheCLISyncsIt is the CLI's sequence: a checked
// sync, the uploads it asks for, the same sync again to mark them synced, then an edit of
// the file in the directory and a checked sync of it.
func (s *KnowledgeFilesSuite) TestAFileEditedAfterItWasUploadedSyncsAsTheCLISyncsIt() {
	manual, scanned := extractFixture(s.T(), "manual.pdf"), extractFixture(s.T(), "scanned.pdf")
	s.Equal([]string{"manual.pdf"}, *s.checkedSyncFiles("v1", s.declared("manual.pdf", manual)).KnowledgeFilesToUpload)
	_, sent, _ := s.upload("manual.pdf", manual, "")
	s.settled(sent.Id)
	s.Empty(*s.checkedSyncFiles("v1", s.declared("manual.pdf", manual)).KnowledgeFilesToUpload)

	edited := s.checkedSyncFiles("v2", s.declared("manual.pdf", scanned))

	s.Equal([]string{"manual.pdf"}, *edited.KnowledgeFilesToUpload)
	_, sent, _ = s.upload("manual.pdf", scanned, "")
	s.settled(sent.Id)
	s.Empty(*s.checkedSyncFiles("v2", s.declared("manual.pdf", scanned)).KnowledgeFilesToUpload)
	s.True(s.checkedSyncFiles("v2", s.declared("manual.pdf", scanned)).Unchanged)
}

func (s *KnowledgeFilesSuite) checkedSyncFiles(hash string, files ...KnowledgeFileDigest) SyncAgentResult {
	return s.syncFloor(s.namespace, hash, map[string]any{"check_changes": true, "knowledge_files": append([]KnowledgeFileDigest{}, files...)})
}

func (s *KnowledgeFilesSuite) syncFiles(hash string, files ...KnowledgeFileDigest) SyncAgentResult {
	return s.syncFloor(s.namespace, hash, map[string]any{"knowledge_files": append([]KnowledgeFileDigest{}, files...)})
}

func (s *KnowledgeFilesSuite) declared(source string, data []byte) KnowledgeFileDigest {
	digest := sha256.Sum256(data)
	return KnowledgeFileDigest{Source: source, Sha256: hex.EncodeToString(digest[:])}
}
