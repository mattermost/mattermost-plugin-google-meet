// Copyright (c) 2015-present Mattermost, Inc. All Rights Reserved.
// See LICENSE.txt for license information.

import type {Client4} from '@mattermost/client';

import {fakeGoogle} from '../lib/fake_google';
import type {FakeTranscriptEntry} from '../lib/fake_google';
import {connectUser} from '../lib/kv';
import {clientFor, executeCommand, fileText, recentPosts, runPollCycle, threadReplies} from '../lib/meet_api';
import {ensureMeetPlugin} from '../lib/meet_plugin';
import {expect, test} from '../lib/test';

const VTT_CUE = /^\d\d:\d\d:\d\d\.\d{3} --> \d\d:\d\d:\d\d\.\d{3}$/;

/** The transcript.vtt's lines after the header: each cue's timing line, then its text line. */
const cues = (...texts: string[]) => ['WEBVTT', '', ...texts.flatMap((text, i) => [...(i ? [''] : []), expect.stringMatching(VTT_CUE), text])];

/**
 * Starts a meeting with /meet start and holds a finished conference in its space with a transcript
 * of `entries`. Returns the meeting post, whose thread the plugin posts the transcript in.
 */
async function holdConferenceWithTranscript(client: Client4, channelId: string, entries: FakeTranscriptEntry[]) {
    await executeCommand(client, channelId, '/meet start Planning');
    const [space] = await fakeGoogle.spaces();
    const [meetingPost] = await recentPosts(client, channelId);
    const conference = await fakeGoogle.startConference(space.name);
    await fakeGoogle.addArtifact(conference, 'transcript', {entries});
    await fakeGoogle.endConference(conference);
    return meetingPost;
}

/** Waits for the transcript reply in the meeting's thread and returns the lines of its transcript.vtt. */
async function transcriptLines(client: Client4, meetingPost: {id: string}) {
    await expect.poll(async () => (await threadReplies(client, meetingPost.id)).length, {message: 'transcript reply was not posted'}).toBeGreaterThan(0);
    const [reply] = await threadReplies(client, meetingPost.id);
    expect(reply.type).toBe('custom_gmeet_transcript');
    expect(reply.metadata.files?.[0].name).toBe('transcript.vtt');
    expect(reply.props.captions).toEqual([{file_id: reply.file_ids![0]}]);
    return (await fileText(client, reply.file_ids![0])).trimEnd().split('\n');
}

const participantListRequests = async () => (await fakeGoogle.requests()).filter((r) => r.methodId === 'meet.conferenceRecords.participants.list');

test.describe('transcript speakers', {tag: '@contract-fake'}, () => {
    /**
     * @objective Verify that each line of the posted transcript.vtt names its speaker, whether they joined signed in, anonymously or by phone, and that the conference's participants are listed from Google only once
     *
     * @precondition
     * The user's Google token is seeded directly into the plugin KV store (no Google sign-in); the conference, its transcript and participants are created through the fake's control API, and the poll cycle is triggered with POST /admin/poll-now
     */
    test('names the speaker of every transcript line', {tag: '@google_meet'}, async ({pw}) => {
        // # Enable the plugin, connect a regular user and start a meeting in Town Square
        const {adminClient, user, team} = await pw.initSetup();
        await ensureMeetPlugin(adminClient);
        await connectUser(user.id);
        const client = await clientFor(user);
        const channel = await client.getChannelByName(team.id, 'town-square');

        // # Hold a conference with a transcript spoken by a signed-in user, an anonymous guest and a phone participant, and run a poll cycle
        const meetingPost = await holdConferenceWithTranscript(client, channel.id, [
            {text: 'Welcome, everyone.', speaker: 'alice', speakerName: 'Alice Example'},
            {text: 'Thanks for having me.', speaker: 'guest', speakerName: 'Guest Visitor', speakerKind: 'anonymousUser'},
            {text: 'I can hear you.', speaker: 'phone', speakerName: '+1 555-***-**12', speakerKind: 'phoneUser'},
            {text: 'First item: the roadmap.', speaker: 'alice', speakerName: 'Alice Example'},
        ]);
        await runPollCycle(adminClient);

        // * Verify every cue is prefixed with its speaker's display name
        expect(await transcriptLines(client, meetingPost)).toEqual(cues(
            'Alice Example: Welcome, everyone.',
            'Guest Visitor: Thanks for having me.',
            '+1 555-***-**12: I can hear you.',
            'Alice Example: First item: the roadmap.',
        ));

        // * Verify the plugin listed the conference's participants in one request
        expect((await participantListRequests()).map((r) => r.status)).toEqual([200]);
    });

    /**
     * @objective Verify that when Google temporarily fails to list the participants, the transcript is held back instead of being posted without names, and is posted with names once the next poll cycle succeeds
     *
     * @precondition
     * The user's Google token is seeded directly into the plugin KV store (no Google sign-in); the first participant list call is made to fail with the fake's failNext
     */
    test('retries the transcript when the participant list fails temporarily', {tag: '@google_meet'}, async ({pw}) => {
        // # Enable the plugin, connect a regular user and start a meeting in Town Square
        const {adminClient, user, team} = await pw.initSetup();
        await ensureMeetPlugin(adminClient);
        await connectUser(user.id);
        const client = await clientFor(user);
        const channel = await client.getChannelByName(team.id, 'town-square');

        // # Hold a conference with a transcript by two speakers, make the first participant list call fail with a 503, and run a poll cycle
        const meetingPost = await holdConferenceWithTranscript(client, channel.id, [
            {text: 'Can everyone hear me?', speaker: 'alice', speakerName: 'Alice Example'},
            {text: 'Loud and clear.', speaker: 'bob', speakerName: 'Bob Example'},
        ]);
        await fakeGoogle.failNext('meet.conferenceRecords.participants.list', 503);
        await runPollCycle(adminClient);

        // * Verify nothing was posted in the thread
        expect(await threadReplies(client, meetingPost.id)).toHaveLength(0);

        // # Run another poll cycle, now that Google answers
        await runPollCycle(adminClient);

        // * Verify the transcript is posted with both speakers named, after exactly one failed and one successful list call
        expect(await transcriptLines(client, meetingPost)).toEqual(cues('Alice Example: Can everyone hear me?', 'Bob Example: Loud and clear.'));
        expect((await participantListRequests()).map((r) => r.status)).toEqual([503, 200]);
    });

    /**
     * @objective Verify that when Google refuses to list the participants for good, the transcript is posted without names right away and is not retried
     *
     * @precondition
     * The user's Google token is seeded directly into the plugin KV store (no Google sign-in); the first participant list call is made to fail with a 403 using the fake's failNext
     */
    test('posts lines without a name when the participant list is refused', {tag: '@google_meet'}, async ({pw}) => {
        // # Enable the plugin, connect a regular user and start a meeting in Town Square
        const {adminClient, user, team} = await pw.initSetup();
        await ensureMeetPlugin(adminClient);
        await connectUser(user.id);
        const client = await clientFor(user);
        const channel = await client.getChannelByName(team.id, 'town-square');

        // # Hold a conference with a transcript by two speakers, make the participant list call fail with a 403, and run a poll cycle
        const meetingPost = await holdConferenceWithTranscript(client, channel.id, [
            {text: 'Can everyone hear me?', speaker: 'alice', speakerName: 'Alice Example'},
            {text: 'Loud and clear.', speaker: 'bob', speakerName: 'Bob Example'},
        ]);
        await fakeGoogle.failNext('meet.conferenceRecords.participants.list', 403);
        await runPollCycle(adminClient);

        // * Verify the transcript is posted without any speaker names
        expect(await transcriptLines(client, meetingPost)).toEqual(cues('Can everyone hear me?', 'Loud and clear.'));

        // # Run another poll cycle
        await runPollCycle(adminClient);

        // * Verify the transcript was posted once and the participants were not listed again
        expect(await threadReplies(client, meetingPost.id)).toHaveLength(1);
        expect((await participantListRequests()).map((r) => r.status)).toEqual([403]);
    });
});
