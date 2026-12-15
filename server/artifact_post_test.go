// Copyright (c) 2026-present Mattermost, Inc. All Rights Reserved.
// See LICENSE.txt for license information.

package main

import (
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mattermost/mattermost-plugin-google-meet/server/store/kvstore"
)

func TestMarkMeetingEndedRemovesJoinLink(t *testing.T) {
	meetURL := "https://meet.google.com/abc-defg-hij"
	endTime := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	startTime := endTime.Add(-30 * time.Minute)

	api := &mockPluginAPI{
		post: &model.Post{
			Id:       "post1",
			CreateAt: startTime.UnixMilli(),
			Message:  "I have started a meeting",
			Props: model.StringInterface{
				"meeting_link":  meetURL,
				"meeting_topic": "Standup",
				"attachments": []*model.SlackAttachment{{
					Fallback: "Meeting started.\n\nMeeting URL: " + meetURL,
					Title:    "Standup",
					Text:     "Meeting URL: " + meetURL,
				}},
			},
		},
	}
	p := &Plugin{}
	p.SetAPI(api)

	err := p.markMeetingEnded("post1", &endTime)
	require.NoError(t, err)

	require.NotNil(t, api.post)
	assert.Equal(t, "The meeting has ended.", api.post.Message)
	assert.Equal(t, true, api.post.Props["meeting_ended"])
	assert.Equal(t, endTime.UnixMilli(), api.post.Props["meeting_end_time"])
	_, hasLink := api.post.Props["meeting_link"]
	assert.False(t, hasLink, "meeting_link should be removed")

	attachments, ok := api.post.Props["attachments"].([]*model.SlackAttachment)
	require.True(t, ok)
	require.Len(t, attachments, 1)
	assert.Equal(t, "Standup", attachments[0].Title)
	assert.Contains(t, attachments[0].Text, "The meeting has ended.")
	assert.Contains(t, attachments[0].Text, "Meeting Summary")
	assert.Contains(t, attachments[0].Text, "Date:")
	assert.Contains(t, attachments[0].Text, "Meeting Length: 30 minute(s)")
	assert.NotContains(t, attachments[0].Text, meetURL)
}

func TestMarkMeetingEndedWithoutAttachments(t *testing.T) {
	endTime := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	startTime := endTime.Add(-45 * time.Minute)

	api := &mockPluginAPI{
		post: &model.Post{
			Id:       "post2",
			CreateAt: startTime.UnixMilli(),
			Message:  "A new Google Meet conference has started.",
			Props: model.StringInterface{
				"meeting_code": "abc-defg-hij",
				"description":  "Weekly sync",
			},
		},
	}
	p := &Plugin{}
	p.SetAPI(api)

	err := p.markMeetingEnded("post2", &endTime)
	require.NoError(t, err)

	assert.Equal(t, true, api.post.Props["meeting_ended"])
	attachments, ok := api.post.Props["attachments"].([]*model.SlackAttachment)
	require.True(t, ok, "summary attachment should always be created")
	require.Len(t, attachments, 1)
	assert.Equal(t, "Weekly sync", attachments[0].Title)
	assert.Contains(t, attachments[0].Text, "Meeting Summary")
	assert.Contains(t, attachments[0].Text, "Meeting Length: 45 minute(s)")
}

func TestMarkMeetingEndedIncludesExistingArtifactLinks(t *testing.T) {
	endTime := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	recordingURL := "https://drive.google.com/file/d/rec1"

	api := &mockPluginAPI{
		post: &model.Post{
			Id:       "post3",
			CreateAt: endTime.Add(-10 * time.Minute).UnixMilli(),
			Props: model.StringInterface{
				"meeting_topic": "Demo",
				"artifact_links": []any{
					map[string]any{"label": artifactLabelRecording, "url": recordingURL},
				},
			},
		},
	}
	p := &Plugin{}
	p.SetAPI(api)

	err := p.markMeetingEnded("post3", &endTime)
	require.NoError(t, err)

	attachments, ok := api.post.Props["attachments"].([]*model.SlackAttachment)
	require.True(t, ok)
	require.Len(t, attachments, 1)
	assert.Contains(t, attachments[0].Text, "- [Recording link]("+recordingURL+")")
	assert.Contains(t, attachments[0].Fallback, "- Recording link: "+recordingURL)
}

func TestAppendMeetingArtifactLinkUpdatesEndedMeeting(t *testing.T) {
	endTime := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	recordingURL := "https://drive.google.com/file/d/rec1"

	api := &mockPluginAPI{
		post: &model.Post{
			Id:       "post4",
			CreateAt: endTime.Add(-20 * time.Minute).UnixMilli(),
			Props: model.StringInterface{
				"meeting_topic":    "Demo",
				"meeting_ended":    true,
				"meeting_end_time": endTime.UnixMilli(),
				"attachments": []*model.SlackAttachment{{
					Title:    "Demo",
					Text:     "The meeting has ended.",
					Fallback: "The meeting has ended.",
				}},
			},
		},
	}
	p := &Plugin{}
	p.SetAPI(api)

	err := p.appendMeetingArtifactLink("post4", artifactLabelRecording, recordingURL)
	require.NoError(t, err)

	links, ok := api.post.Props["artifact_links"].([]any)
	require.True(t, ok)
	require.Len(t, links, 1)

	attachments, ok := api.post.Props["attachments"].([]*model.SlackAttachment)
	require.True(t, ok)
	require.Len(t, attachments, 1)
	assert.Contains(t, attachments[0].Text, "- [Recording link]("+recordingURL+")")
	assert.Contains(t, attachments[0].Fallback, "- Recording link: "+recordingURL)
}

func TestAppendMeetingArtifactLinkDedupesByURL(t *testing.T) {
	recordingURL := "https://drive.google.com/file/d/rec1"

	api := &mockPluginAPI{
		post: &model.Post{
			Id: "post5",
			Props: model.StringInterface{
				"meeting_ended": true,
				"artifact_links": []any{
					map[string]any{"label": artifactLabelRecording, "url": recordingURL},
				},
			},
		},
	}
	p := &Plugin{}
	p.SetAPI(api)

	err := p.appendMeetingArtifactLink("post5", artifactLabelRecording, recordingURL)
	require.NoError(t, err)

	links, ok := api.post.Props["artifact_links"].([]any)
	require.True(t, ok)
	assert.Len(t, links, 1)
}

func TestAppendMeetingArtifactLinkSameURLDifferentLabels(t *testing.T) {
	docURL := "https://docs.google.com/document/d/shared-doc"

	api := &mockPluginAPI{
		post: &model.Post{
			Id:       "post7",
			CreateAt: time.Now().Add(-10 * time.Minute).UnixMilli(),
			Props: model.StringInterface{
				"meeting_ended":    true,
				"meeting_end_time": time.Now().UnixMilli(),
				"artifact_links": []any{
					map[string]any{"label": artifactLabelTranscript, "url": docURL},
				},
			},
		},
	}
	p := &Plugin{}
	p.SetAPI(api)

	err := p.appendMeetingArtifactLink("post7", artifactLabelSmartNote, docURL)
	require.NoError(t, err)

	links, ok := api.post.Props["artifact_links"].([]any)
	require.True(t, ok)
	require.Len(t, links, 2, "same URL with different labels should both be kept")

	attachments, ok := api.post.Props["attachments"].([]*model.SlackAttachment)
	require.True(t, ok)
	require.Len(t, attachments, 1)
	assert.Contains(t, attachments[0].Text, "- [Transcript link]("+docURL+")")
	assert.Contains(t, attachments[0].Text, "- [Smart notes link]("+docURL+")")
}

func TestAppendMeetingArtifactLinkBeforeMeetingEnded(t *testing.T) {
	meetURL := "https://meet.google.com/abc-defg-hij"
	recordingURL := "https://drive.google.com/file/d/rec1"

	api := &mockPluginAPI{
		post: &model.Post{
			Id: "post6",
			Props: model.StringInterface{
				"meeting_link": meetURL,
				"attachments": []*model.SlackAttachment{{
					Title: "Standup",
					Text:  "Meeting URL: " + meetURL,
				}},
			},
		},
	}
	p := &Plugin{}
	p.SetAPI(api)

	err := p.appendMeetingArtifactLink("post6", artifactLabelRecording, recordingURL)
	require.NoError(t, err)

	links, ok := api.post.Props["artifact_links"].([]any)
	require.True(t, ok)
	require.Len(t, links, 1)

	attachments, ok := api.post.Props["attachments"].([]*model.SlackAttachment)
	require.True(t, ok)
	require.Len(t, attachments, 1)
	assert.Contains(t, attachments[0].Text, meetURL, "active meeting attachment should remain unchanged")
}

func TestPostRecordingIncludesAttachmentFallback(t *testing.T) {
	recordingURL := "https://drive.google.com/file/d/rec1"
	api := &mockPluginAPI{}
	p := &Plugin{botID: "bot1"}
	p.SetAPI(api)

	err := p.postRecording("chan1", "root1", &meetRecording{
		Name:  "recordings/rec1",
		State: meetStateFileGenerated,
		DriveDestination: &driveDestination{
			ExportURI: recordingURL,
		},
	})
	require.NoError(t, err)

	require.NotNil(t, api.post)
	attachments, ok := api.post.Props["attachments"].([]*model.SlackAttachment)
	require.True(t, ok)
	require.Len(t, attachments, 1)
	assert.Contains(t, attachments[0].Text, recordingURL)
	assert.Contains(t, attachments[0].Fallback, recordingURL)
	assert.Contains(t, attachments[0].Fallback, "View recording in Google Drive")
}

func TestPostSmartNoteIncludesAttachmentFallback(t *testing.T) {
	docURL := "https://docs.google.com/document/d/note1"
	api := &mockPluginAPI{}
	p := &Plugin{botID: "bot1"}
	p.SetAPI(api)

	err := p.postSmartNote("chan1", "root1", &meetSmartNote{
		Name:  "smartNotes/note1",
		State: meetStateFileGenerated,
		DocsDestination: &docsDestination{
			ExportURI: docURL,
		},
	})
	require.NoError(t, err)

	attachments, ok := api.post.Props["attachments"].([]*model.SlackAttachment)
	require.True(t, ok)
	require.Len(t, attachments, 1)
	assert.Contains(t, attachments[0].Fallback, docURL)
}

func TestPostTranscriptSkipsLinkAttachmentWithoutExportURI(t *testing.T) {
	api := &mockPluginAPI{}
	p := &Plugin{botID: "bot1"}
	p.SetAPI(api)

	err := p.postTranscript(&kvstore.OAuth2Token{}, p.newParticipantNames(&kvstore.OAuth2Token{}, "conferenceRecords/rec1"), "chan1", "root1", &meetTranscript{
		Name:  "transcripts/tr1",
		State: meetStateFileGenerated,
	})
	require.NoError(t, err)

	_, hasAttachments := api.post.Props["attachments"]
	assert.False(t, hasAttachments, "transcript without export URI should not add link attachment")
}

func TestPostTranscriptIncludesAttachmentFallback(t *testing.T) {
	docURL := "https://docs.google.com/document/d/tr1"
	api := &mockPluginAPI{}
	p := &Plugin{botID: "bot1"}
	p.SetAPI(api)

	err := p.postTranscript(&kvstore.OAuth2Token{}, p.newParticipantNames(&kvstore.OAuth2Token{}, "conferenceRecords/rec1"), "chan1", "root1", &meetTranscript{
		Name:  "transcripts/tr1",
		State: meetStateFileGenerated,
		DocsDestination: &docsDestination{
			ExportURI: docURL,
		},
	})
	require.NoError(t, err)

	attachments, ok := api.post.Props["attachments"].([]*model.SlackAttachment)
	require.True(t, ok)
	require.Len(t, attachments, 1)
	assert.Contains(t, attachments[0].Fallback, docURL)
}

const (
	speakerTestEntries = `{"transcriptEntries": [
			{"name": "conferenceRecords/rec1/transcripts/t1/entries/1", "participant": "conferenceRecords/rec1/participants/alice", "text": "Welcome, everyone.", "startTime": "2026-01-15T09:30:00Z", "endTime": "2026-01-15T09:30:04Z"}
		]}`
	speakerTestParticipants = `{"participants": [
			{"name": "conferenceRecords/rec1/participants/alice", "signedinUser": {"user": "users/1", "displayName": "Alice Example"}}
		]}`
)

// speakerTestServer serves one conference with a single transcript by alice. The participant list
// is answered by participants, which may fail, and every request for it is counted.
func speakerTestServer(t *testing.T, participants func(w http.ResponseWriter, call int)) *int {
	t.Helper()
	lists := map[string]string{
		"/v2/conferenceRecords/rec1/recordings":             `{}`,
		"/v2/conferenceRecords/rec1/smartNotes":             `{}`,
		"/v2/conferenceRecords/rec1/transcripts":            `{"transcripts": [{"name": "conferenceRecords/rec1/transcripts/t1", "state": "FILE_GENERATED"}]}`,
		"/v2/conferenceRecords/rec1/transcripts/t1/entries": speakerTestEntries,
	}
	var mu sync.Mutex
	calls := 0
	withMeetServer(t, func(w http.ResponseWriter, r *http.Request) {
		if body, ok := lists[r.URL.Path]; ok {
			_, _ = w.Write([]byte(body))
			return
		}
		assert.Equal(t, "/v2/conferenceRecords/rec1/participants", r.URL.Path)
		mu.Lock()
		calls++
		call := calls
		mu.Unlock()
		participants(w, call)
	})
	return &calls
}

func speakerTestPoll(t *testing.T) (*Plugin, *mockPluginAPI, *mockKVStore) {
	t.Helper()
	api := &mockPluginAPI{captureAllPosts: true}
	kv := newMockKVStore()
	require.NoError(t, kv.StoreConferencePostState("conferenceRecords/rec1", &kvstore.ConferencePostState{
		MeetingPostID: "root1",
		ThreadRootID:  "root1",
		ChannelID:     "chan1",
	}))
	return pollTestPlugin(t, api, kv), api, kv
}

func postedTranscripts(t *testing.T, kv *mockKVStore) []string {
	t.Helper()
	state, err := kv.GetConferencePostState("conferenceRecords/rec1")
	require.NoError(t, err)
	return state.PostedTranscriptIDs
}

func TestPollConferenceArtifactsNamesTranscriptSpeakersListingParticipantsOnce(t *testing.T) {
	// Two transcripts of one conference. Alice and Bob speak in both and are listed; the phone
	// participant is not listed; one entry has no participant and carol's only entry is blank.
	lists := map[string]string{
		"/v2/conferenceRecords/rec1/recordings": `{}`,
		"/v2/conferenceRecords/rec1/smartNotes": `{}`,
		"/v2/conferenceRecords/rec1/transcripts": `{"transcripts": [
			{"name": "conferenceRecords/rec1/transcripts/t1", "state": "FILE_GENERATED"},
			{"name": "conferenceRecords/rec1/transcripts/t2", "state": "FILE_GENERATED"}
		]}`,
		"/v2/conferenceRecords/rec1/transcripts/t1/entries": `{"transcriptEntries": [
			{"name": "conferenceRecords/rec1/transcripts/t1/entries/1", "participant": "conferenceRecords/rec1/participants/alice", "text": "Welcome, everyone.", "startTime": "2026-01-15T09:30:00Z", "endTime": "2026-01-15T09:30:04Z"},
			{"name": "conferenceRecords/rec1/transcripts/t1/entries/2", "participant": "conferenceRecords/rec1/participants/bob", "text": "Thanks.", "startTime": "2026-01-15T09:30:05Z", "endTime": "2026-01-15T09:30:09Z"},
			{"name": "conferenceRecords/rec1/transcripts/t1/entries/3", "participant": "conferenceRecords/rec1/participants/phone", "text": "Can you hear me?", "startTime": "2026-01-15T09:30:10Z", "endTime": "2026-01-15T09:30:14Z"},
			{"name": "conferenceRecords/rec1/transcripts/t1/entries/4", "participant": "conferenceRecords/rec1/participants/carol", "text": " ", "startTime": "2026-01-15T09:30:15Z", "endTime": "2026-01-15T09:30:16Z"},
			{"name": "conferenceRecords/rec1/transcripts/t1/entries/5", "text": "Who said that?", "startTime": "2026-01-15T09:30:17Z", "endTime": "2026-01-15T09:30:19Z"},
			{"name": "conferenceRecords/rec1/transcripts/t1/entries/6", "participant": "conferenceRecords/rec1/participants/alice", "text": "Yes.", "startTime": "2026-01-15T09:30:20Z", "endTime": "2026-01-15T09:30:24Z"}
		]}`,
		"/v2/conferenceRecords/rec1/transcripts/t2/entries": `{"transcriptEntries": [
			{"name": "conferenceRecords/rec1/transcripts/t2/entries/1", "participant": "conferenceRecords/rec1/participants/bob", "text": "Round two.", "startTime": "2026-01-15T10:00:00Z", "endTime": "2026-01-15T10:00:04Z"},
			{"name": "conferenceRecords/rec1/transcripts/t2/entries/2", "participant": "conferenceRecords/rec1/participants/phone", "text": "Still here.", "startTime": "2026-01-15T10:00:05Z", "endTime": "2026-01-15T10:00:09Z"}
		]}`,
		"/v2/conferenceRecords/rec1/participants": `{"participants": [
			{"name": "conferenceRecords/rec1/participants/alice", "signedinUser": {"user": "users/1", "displayName": "Alice Example"}},
			{"name": "conferenceRecords/rec1/participants/bob", "anonymousUser": {"displayName": "Bob Guest"}}
		]}`,
	}
	// Every request other than the artifact lists is counted, so a repeated or stray lookup shows up.
	var mu sync.Mutex
	lookups := map[string]int{}
	withMeetServer(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		lookups[r.URL.Path]++
		mu.Unlock()
		body, ok := lists[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(body))
	})

	p, api, kv := speakerTestPoll(t)
	p.pollConferenceArtifacts(kv, newTestToken(), "conferenceRecords/rec1")

	require.Len(t, api.uploads, 2)
	assert.Equal(t, "WEBVTT\n\n"+
		"09:30:00.000 --> 09:30:04.000\nAlice Example: Welcome, everyone.\n\n"+
		"09:30:05.000 --> 09:30:09.000\nBob Guest: Thanks.\n\n"+
		"09:30:10.000 --> 09:30:14.000\nCan you hear me?\n\n"+
		"09:30:17.000 --> 09:30:19.000\nWho said that?\n\n"+
		"09:30:20.000 --> 09:30:24.000\nAlice Example: Yes.\n\n", string(api.uploads[0]))
	assert.Equal(t, "WEBVTT\n\n"+
		"10:00:00.000 --> 10:00:04.000\nBob Guest: Round two.\n\n"+
		"10:00:05.000 --> 10:00:09.000\nStill here.\n\n", string(api.uploads[1]))

	// Each transcript is still posted in the thread, with its file as captions.
	require.Len(t, api.allPosts, 2)
	for _, post := range api.allPosts {
		assert.Equal(t, postTypeTranscript, post.Type)
		assert.Equal(t, "root1", post.RootId)
		require.Len(t, post.FileIds, 1)
		assert.Equal(t, []any{map[string]any{"file_id": post.FileIds[0]}}, post.GetProp("captions"))
	}
	assert.ElementsMatch(t, []string{"conferenceRecords/rec1/transcripts/t1", "conferenceRecords/rec1/transcripts/t2"}, postedTranscripts(t, kv))

	// One participant list for the whole conference, not one request per speaker or transcript.
	assert.Equal(t, 1, lookups["/v2/conferenceRecords/rec1/participants"])
	assert.Equal(t, 1, lookups["/v2/conferenceRecords/rec1/transcripts/t1/entries"])
}

func TestPollConferenceArtifactsRetriesTranscriptWhenParticipantListFailsTemporarily(t *testing.T) {
	for name, status := range map[string]int{"rate limited": http.StatusTooManyRequests, "server error": http.StatusServiceUnavailable} {
		t.Run(name, func(t *testing.T) {
			calls := speakerTestServer(t, func(w http.ResponseWriter, call int) {
				if call == 1 {
					w.WriteHeader(status)
					return
				}
				_, _ = w.Write([]byte(speakerTestParticipants))
			})
			p, api, kv := speakerTestPoll(t)

			p.pollConferenceArtifacts(kv, newTestToken(), "conferenceRecords/rec1")
			assert.Empty(t, api.allPosts, "the transcript must wait for the speakers' names")
			assert.Empty(t, postedTranscripts(t, kv), "the transcript must not be marked as posted")

			p.startPollCycle()
			p.pollConferenceArtifacts(kv, newTestToken(), "conferenceRecords/rec1")
			require.Len(t, api.uploads, 1)
			assert.Contains(t, string(api.uploads[0]), "Alice Example: Welcome, everyone.")
			assert.Equal(t, []string{"conferenceRecords/rec1/transcripts/t1"}, postedTranscripts(t, kv))
			assert.Equal(t, 2, *calls)
		})
	}
}

func TestPollConferenceArtifactsPostsTranscriptWithoutNamesWhenParticipantListFailsPermanently(t *testing.T) {
	for name, status := range map[string]int{"not found": http.StatusNotFound, "forbidden": http.StatusForbidden} {
		t.Run(name, func(t *testing.T) {
			calls := speakerTestServer(t, func(w http.ResponseWriter, _ int) { w.WriteHeader(status) })
			p, api, kv := speakerTestPoll(t)

			p.pollConferenceArtifacts(kv, newTestToken(), "conferenceRecords/rec1")

			require.Len(t, api.uploads, 1)
			assert.Equal(t, "WEBVTT\n\n09:30:00.000 --> 09:30:04.000\nWelcome, everyone.\n\n", string(api.uploads[0]))
			assert.Equal(t, []string{"conferenceRecords/rec1/transcripts/t1"}, postedTranscripts(t, kv))
			assert.Equal(t, 1, *calls)
		})
	}
}

func TestPollConferenceArtifactsPostsTranscriptWithoutNamesAfterRepeatedTemporaryFailures(t *testing.T) {
	calls := speakerTestServer(t, func(w http.ResponseWriter, _ int) { w.WriteHeader(http.StatusInternalServerError) })
	p, api, kv := speakerTestPoll(t)

	for cycle := 1; cycle < maxSpeakerLookupAttempts; cycle++ {
		p.startPollCycle()
		p.pollConferenceArtifacts(kv, newTestToken(), "conferenceRecords/rec1")
		assert.Empty(t, api.allPosts, "cycle %d", cycle)
		assert.Empty(t, postedTranscripts(t, kv), "cycle %d", cycle)
	}

	p.startPollCycle()
	p.pollConferenceArtifacts(kv, newTestToken(), "conferenceRecords/rec1")
	require.Len(t, api.uploads, 1)
	assert.Equal(t, "WEBVTT\n\n09:30:00.000 --> 09:30:04.000\nWelcome, everyone.\n\n", string(api.uploads[0]))
	assert.Equal(t, []string{"conferenceRecords/rec1/transcripts/t1"}, postedTranscripts(t, kv))
	assert.Equal(t, maxSpeakerLookupAttempts, *calls)
}

func TestPollConferenceArtifactsCountsEachPollCycleOnce(t *testing.T) {
	speakerTestServer(t, func(w http.ResponseWriter, _ int) { w.WriteHeader(http.StatusServiceUnavailable) })
	p, api, kv := speakerTestPoll(t)

	for cycle := 1; cycle < maxSpeakerLookupAttempts; cycle++ {
		p.startPollCycle()
		p.pollConferenceArtifacts(kv, newTestToken(), "conferenceRecords/rec1")
		p.pollConferenceArtifacts(kv, newTestToken(), "conferenceRecords/rec1")
		assert.Empty(t, api.allPosts, "cycle %d", cycle)
		assert.Empty(t, postedTranscripts(t, kv), "cycle %d", cycle)
	}

	p.startPollCycle()
	p.pollConferenceArtifacts(kv, newTestToken(), "conferenceRecords/rec1")
	require.Len(t, api.uploads, 1)
	assert.Equal(t, []string{"conferenceRecords/rec1/transcripts/t1"}, postedTranscripts(t, kv))
}

func TestPollConferenceArtifactsKeepsExhaustedRetriesUntilTranscriptIsPosted(t *testing.T) {
	speakerTestServer(t, func(w http.ResponseWriter, _ int) { w.WriteHeader(http.StatusServiceUnavailable) })
	p, api, kv := speakerTestPoll(t)

	for cycle := 1; cycle < maxSpeakerLookupAttempts; cycle++ {
		p.startPollCycle()
		p.pollConferenceArtifacts(kv, newTestToken(), "conferenceRecords/rec1")
	}

	api.postErr = &model.AppError{Message: "create failed"}
	p.startPollCycle()
	p.pollConferenceArtifacts(kv, newTestToken(), "conferenceRecords/rec1")
	assert.Empty(t, postedTranscripts(t, kv), "the failed post must not be marked as posted")

	api.postErr = nil
	p.startPollCycle()
	p.pollConferenceArtifacts(kv, newTestToken(), "conferenceRecords/rec1")
	assert.Equal(t, []string{"conferenceRecords/rec1/transcripts/t1"}, postedTranscripts(t, kv), "the transcript must not wait for a fresh retry budget")
	_, tracked := p.speakerLookupAttempts.Load("conferenceRecords/rec1/transcripts/t1")
	assert.False(t, tracked, "the retry state is cleared once the transcript is posted")
}

func TestPollConferenceArtifactsSharesParticipantListAcrossVisitsInACycle(t *testing.T) {
	calls := speakerTestServer(t, func(w http.ResponseWriter, _ int) { w.WriteHeader(http.StatusServiceUnavailable) })
	p, _, kv := speakerTestPoll(t)

	p.startPollCycle()
	p.pollConferenceArtifacts(kv, newTestToken(), "conferenceRecords/rec1")
	p.pollConferenceArtifacts(kv, newTestToken(), "conferenceRecords/rec1")
	assert.Equal(t, 1, *calls, "the second visit reuses the first visit's lookup")

	p.startPollCycle()
	p.pollConferenceArtifacts(kv, newTestToken(), "conferenceRecords/rec1")
	assert.Equal(t, 2, *calls, "the next cycle looks the participants up again")
}
