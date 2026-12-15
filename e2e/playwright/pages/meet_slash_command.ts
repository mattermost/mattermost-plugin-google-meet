// Copyright (c) 2015-present Mattermost, Inc. All Rights Reserved.
// See LICENSE.txt for license information.

import type {ChannelsPage} from '@mattermost/playwright-lib';
import {expect, type Locator, type Response} from '@playwright/test';

/** The `/meet` slash command as typed into the channel message box (server/command/command.go). */
export class MeetSlashCommand {
    static readonly trigger = '/meet';

    constructor(private readonly channelsPage: ChannelsPage) {}

    /**
     * Sends `/meet [...args]` and waits for the server to finish handling it (same approach as
     * mattermost-server's demo plugin specs, sendDemoSlashCommand).
     */
    async run(...args: string[]): Promise<Response> {
        const page = this.channelsPage.page;
        const executed = page.waitForResponse((r) => r.url().includes('/api/v4/commands/execute') && r.request().method() === 'POST');
        const postCreate = this.channelsPage.centerView.postCreate;
        await postCreate.input.fill([MeetSlashCommand.trigger, ...args].join(' '));

        // A failed command leaves "Unable to execute command." under the composer until the message is edited.
        // The rich-text editor in newer servers reports edits after a short debounce, and a send before that
        // submits the old message, which is skipped while the error is still set. The error clearing shows
        // the edit has been reported.
        await expect(this.commandFailed).toBeHidden();

        // playwright-lib's sendMessage reads the composer with inputValue(), which fails on the rich-text editor in newer servers.
        await postCreate.sendMessageButton.click();
        const response = await executed;

        // The webapp clears the composer and deletes the channel's draft only after the command returns.
        // Wait for that, or navigating right away can restore the command as a draft.
        if (response.ok()) {
            await expect(postCreate.input).toBeEmpty();
        }
        return response;
    }

    /** The error Mattermost shows under the message box when a command fails (AppError from the plugin). */
    get commandFailed(): Locator {
        return this.channelsPage.page.getByText('Unable to execute command.');
    }
}
