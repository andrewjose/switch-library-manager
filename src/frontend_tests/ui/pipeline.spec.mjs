import {readFile} from 'node:fs/promises';
import {test, expect, fixtures} from './app-fixture.mjs';

const pipeline = JSON.parse(await readFile(new URL('./pipeline_fixtures.json', import.meta.url), 'utf8'));
const rows = page => page.locator('#library-table .tabulator-row');

function withPipeline(extra = {}) {
    const data = structuredClone(fixtures);
    data.settings.library_pipeline = structuredClone(pipeline.pipelineSettings);
    data.peanuts = structuredClone(pipeline.peanuts);
    data.pipelinePlan = structuredClone(pipeline.plan);
    data.pipelineApply = structuredClone(pipeline.apply);
    return Object.assign(data, extra);
}

function withInbox(extra = {}) {
    const data = withPipeline(extra);
    Object.assign(data.settings.library_pipeline, pipeline.inboxFolders);
    data.extractReport = structuredClone(pipeline.extract);
    return data;
}

test('Peanuts flags: badge with tooltip on mismatched games only, filter and not-in-library list', async ({app, page}) => {
    await app.open({data: withPipeline()});
    await app.called('GetPeanutsFlags');
    await expect(page.locator('.peanuts-status')).toHaveText('Peanuts list: built-in snapshot, 0.1.11');
    const badges = page.locator('#library-table .peanuts-badge');
    await expect(badges).toHaveCount(1);
    await expect(badges).toHaveText('Peanuts: update');
    await expect(badges).toHaveAttribute('title', /your version v65536; supported v131072 \(1\.0\.2\)\. Your version is older/);
    await expect(rows(page).filter({has: page.locator('.peanuts-badge')})).toContainText('Amber Adventure');

    await page.getByLabel('Peanuts mismatch (1)').check();
    await expect(rows(page)).toHaveCount(1);
    await expect(rows(page)).toContainText('Amber Adventure');
    await page.getByLabel('Peanuts mismatch (1)').uncheck();
    await expect(rows(page)).toHaveCount(2);

    const missing = page.locator('details.peanuts-missing');
    await expect(missing.locator('summary')).toHaveText('Supported by Peanuts but not in library (2)');
    await missing.locator('summary').click();
    await expect(missing).toContainText('Elm Expedition');
    await page.screenshot({path: test.info().outputPath('library-peanuts.png'), fullPage: true});
    await expect(missing).toContainText('v196608 (1.3.0)');
});

test('no Peanuts report means no badges, status line or filter', async ({app, page}) => {
    await app.open();
    await app.called('GetPeanutsFlags');
    await expect(rows(page)).toHaveCount(2);
    await expect(page.locator('.peanuts-bar')).toHaveCount(0);
    await expect(page.locator('.peanuts-badge')).toHaveCount(0);
});

test('Plan is a dry run that shows actions, space, archives, skipped files and warnings', async ({app, page}) => {
    await app.open({data: withPipeline()});
    await app.tab('Library pipeline');
    await expect(page.locator('#pipeline-merge')).toBeChecked();
    await page.locator('#pipeline-trim').uncheck();
    await page.locator('#pipeline-keys').fill('/synthetic/keys');
    await page.getByRole('button', {name: 'Plan (dry run)'}).click();
    await app.called('PlanLibraryPipeline');
    expect((await app.calls('PlanLibraryPipeline'))[0].args[0]).toEqual(
        {unpack: true, merge: true, cleanup: true, trim: false, keys_path: '/synthetic/keys', output_folder: ''});
    expect(await app.calls('ApplyLibraryPipeline')).toHaveLength(0);
    const results = page.locator('#pipeline-results');
    await expect(results.locator('.pipeline-headline')).toHaveText(/^Plan \(dry run, nothing changed\)/);
    await expect(results.locator('.pipeline-card')).toHaveCount(2);
    await expect(results.locator('.pipeline-card[data-action-id="3"]')).toContainText('padding is not all 0xFF');
    await expect(results.locator('.pipeline-space')).toContainText('OK');
    await expect(results.locator('.pipeline-archives')).toContainText('Cobalt Quest.zip');
    await expect(results).toContainText('archive(s) will be unpacked first');
    await expect(results.locator('.pipeline-ignored summary')).toContainText('Show ignored items (1)');
    // Choices made on the tab survive re-rendering.
    await expect(page.locator('#pipeline-trim')).not.toBeChecked();
    await results.getByRole('button', {name: 'Show /synthetic/library/_to_delete'}).click();
    expect((await app.calls('ShowInFolder')).at(-1).args).toEqual(['/synthetic/library/_to_delete']);
});

test('Apply plans first, confirms with the plan summary and the move-only rule, then applies', async ({app, page}) => {
    await app.open({data: withPipeline()});
    await app.tab('Library pipeline');
    await page.getByRole('button', {name: 'Apply…'}).click();
    await app.called('ApplyLibraryPipeline');
    const [plan] = await app.calls('PlanLibraryPipeline');
    const [confirm] = await app.calls('ConfirmLibraryPipeline');
    expect(plan.args[0].merge).toBe(true);
    expect(confirm.args[0]).toContain('1 merge into XCI');
    expect(confirm.args[0]).toContain('2 files moved to _to_delete');
    await expect(page.locator('#pipeline-results .pipeline-headline')).toHaveText(/^Applied: .*2 done, 0 failed$/);
    await expect(page.locator('#pipeline-results .pipeline-card-ready')).toHaveCount(1);
});

test('declining the confirmation applies nothing; an empty plan asks nothing', async ({app, page}) => {
    await app.open({data: withPipeline({pipelinePlan: pipeline.plan}), responses: {ConfirmLibraryPipeline: [{result: false}]}});
    await app.tab('Library pipeline');
    await page.getByRole('button', {name: 'Apply…'}).click();
    await app.called('ConfirmLibraryPipeline');
    await expect(page.locator('#pipeline-results .pipeline-headline')).toHaveText(/^Plan/);
    expect(await app.calls('ApplyLibraryPipeline')).toHaveLength(0);

    await app.queue('PlanLibraryPipeline', [{result: pipeline.emptyPlan}]);
    await page.getByRole('button', {name: 'Apply…'}).click();
    await app.called('PlanLibraryPipeline', 2);
    await app.called('ShowMessage');
    expect((await app.calls('ShowMessage')).at(-1).args.slice(0, 2)).toEqual(['info', 'Nothing to apply']);
    await expect(page.locator('#pipeline-results')).toContainText('Nothing to build or trim.');
    expect(await app.calls('ConfirmLibraryPipeline')).toHaveLength(1);
});

test('a running pipeline shows progress with Cancel and reports errors on the tab', async ({app, page}) => {
    await app.open({data: withPipeline(), responses: {PlanLibraryPipeline: [{defer: 'plan', error: 'library pipeline: cancelled'}]}});
    await app.tab('Library pipeline');
    await page.getByRole('button', {name: 'Plan (dry run)'}).click();
    await app.called('PlanLibraryPipeline');
    await app.emit('updateProgress', {curr: 1, total: 3, message: 'Applying: merge Amber Adventure.nsp'});
    await expect(page.locator('.progress-msg')).toContainText('Applying: merge');
    const cancel = page.getByRole('button', {name: 'Cancel library pipeline'});
    await expect(cancel).toBeVisible();
    await cancel.click();
    await app.called('CancelLibraryPipeline');
    await expect(page.getByRole('button', {name: 'Cancelling…'})).toBeDisabled();
    await app.resolve('plan');
    await expect(page.locator('#pipeline-results .alert-danger')).toHaveText('library pipeline: cancelled');
    await expect(cancel).toBeHidden();
    await expect(page.locator('.wrapper')).not.toHaveClass(/is-loading/);
});

test('Settings saves the library_pipeline section', async ({app, page}) => {
    await app.open({data: withPipeline()});
    await app.tab('Settings');
    await expect(page.locator('#settings-pipeline-peanuts-check')).toBeChecked();
    await page.locator('#settings-pipeline-trim').uncheck();
    await page.locator('#settings-pipeline-trash').fill('_old');
    await page.locator('#settings-pipeline-peanuts-refresh').check();
    await page.locator('#settings-form').getByRole('button', {name: 'Save settings', exact: true}).click();
    await app.called('SaveSettings');
    const saved = (await app.calls('SaveSettings'))[0].args[0].library_pipeline;
    expect(saved).toEqual({...pipeline.pipelineSettings, trim: false, trash_folder: '_old', peanuts_refresh: true});
    // The Library pipeline tab starts from the saved defaults.
    await app.tab('Library pipeline');
    await expect(page.locator('#pipeline-trim')).not.toBeChecked();
    await expect(page.locator('#pipeline')).toContainText('_old');
});

for (const theme of ['light', 'dark']) {
    for (const size of [{width: 1280, height: 800}, {width: 800, height: 600}]) {
        test(`pipeline results stay usable in ${theme} theme at ${size.width}px`, async ({app, page}) => {
            const data = withPipeline();
            data.settings.gui.theme = theme;
            await page.setViewportSize(size);
            await app.open({data});
            await app.tab('Library pipeline');
            await page.getByRole('button', {name: 'Plan (dry run)'}).click();
            await expect(page.locator('#pipeline-results .pipeline-cards')).toBeVisible();
            await expect(page.getByRole('tab', {name: 'Library pipeline', exact: true})).toBeVisible();
            await page.screenshot({path: test.info().outputPath(`pipeline-${theme}-${size.width}.png`), fullPage: true});
        });
    }
}

test('Inbox section shows the saved folders and the three buttons above the existing form', async ({app, page}) => {
    await app.open({data: withInbox()});
    await app.tab('Library pipeline');
    const inbox = page.locator('#pipeline-inbox');
    await expect(inbox.getByLabel('Inbox folder')).toHaveValue('/synthetic/inbox');
    await expect(inbox.getByLabel('Library XCI folder')).toHaveValue('/synthetic/xci');
    await expect(inbox.getByRole('button', {name: 'Extract archives'})).toBeVisible();
    await expect(inbox.getByRole('button', {name: 'Plan inbox (dry run)'})).toBeVisible();
    await expect(inbox.getByRole('button', {name: 'Process inbox…'})).toBeVisible();
    await expect(inbox.locator('.pipeline-inbox-alert')).toHaveCount(0);
    // The folder-mode controls are still there.
    await expect(page.getByRole('button', {name: 'Plan (dry run)'})).toBeVisible();
    await expect(page.getByRole('button', {name: 'Apply…'})).toBeVisible();
    // Browse fills the per-run folder.
    await app.queue('SelectFolder', [{result: '/synthetic/other-inbox'}]);
    await inbox.getByRole('button', {name: 'Browse'}).first().click();
    await expect(inbox.getByLabel('Inbox folder')).toHaveValue('/synthetic/other-inbox');
    await page.screenshot({path: test.info().outputPath('pipeline-inbox.png'), fullPage: true});
});

test('without both folders the Inbox section is an alert with a link to Settings', async ({app, page}) => {
    await app.open({data: withPipeline()});
    await app.tab('Library pipeline');
    const alert = page.locator('.pipeline-inbox-alert');
    await expect(alert).toContainText('not set up');
    await expect(page.getByRole('button', {name: 'Process inbox…'})).toHaveCount(0);
    await expect(page.getByRole('button', {name: 'Extract archives'})).toHaveCount(0);
    await expect(page.getByRole('button', {name: 'Plan (dry run)'})).toBeVisible();
    await alert.getByRole('link', {name: 'Open Settings'}).click();
    await expect(page.locator('#settings-pipeline-inbox')).toBeVisible();
});

test('only one saved inbox folder is still not configured', async ({app, page}) => {
    const half = withPipeline();
    half.settings.library_pipeline.inbox_folder = '/synthetic/inbox';
    await app.open({data: half});
    await app.tab('Library pipeline');
    await expect(page.locator('.pipeline-inbox-alert')).toBeVisible();
    await expect(page.getByRole('button', {name: 'Process inbox…'})).toHaveCount(0);
});

test('Extract archives confirms (archives kept), calls ExtractInbox and shows the report', async ({app, page}) => {
    await app.open({data: withInbox()});
    await app.tab('Library pipeline');
    await page.getByRole('button', {name: 'Extract archives'}).click();
    await app.called('ExtractInbox');
    const [confirm] = await app.calls('ConfirmLibraryPipeline');
    expect(confirm.args[0]).toContain('Archives are kept');
    expect((await app.calls('ExtractInbox'))[0].args[0]).toEqual(
        {inbox_folder: '/synthetic/inbox', library_folder: '/synthetic/xci', dry_run: false});
    expect(await app.calls('PlanLibraryPipeline')).toHaveLength(0);
    const extract = page.locator('#pipeline-results .pipeline-extract');
    await expect(extract.locator('summary')).toContainText('3 archives, 1 extracted');
    await expect(extract.locator('details')).toHaveAttribute('open', '');
    await expect(extract).toContainText('Cobalt Quest.zip');
    await expect(extract).toContainText('archive is encrypted');
});

test('declining the Extract confirmation extracts nothing', async ({app, page}) => {
    await app.open({data: withInbox(), responses: {ConfirmLibraryPipeline: [{result: false}]}});
    await app.tab('Library pipeline');
    await page.getByRole('button', {name: 'Extract archives'}).click();
    await app.called('ConfirmLibraryPipeline');
    expect(await app.calls('ExtractInbox')).toHaveLength(0);
});

test('Plan inbox is a dry run with inbox_run and no extract, and keeps the backend archive hint', async ({app, page}) => {
    const data = withInbox();
    data.pipelinePlan.report.warnings.push('2 archive(s) in the inbox are not extracted; run the extract phase first (--extract)');
    await app.open({data});
    await app.tab('Library pipeline');
    await page.getByRole('button', {name: 'Plan inbox (dry run)'}).click();
    await app.called('PlanLibraryPipeline');
    expect((await app.calls('PlanLibraryPipeline'))[0].args[0]).toEqual({
        unpack: true, merge: true, cleanup: true, trim: true, keys_path: '', output_folder: '',
        inbox_run: true, inbox_folder: '/synthetic/inbox', library_folder: '/synthetic/xci', extract: false});
    expect(await app.calls('ExtractInbox')).toHaveLength(0);
    expect(await app.calls('ApplyLibraryPipeline')).toHaveLength(0);
    await expect(page.locator('#pipeline-results .pipeline-warnings')).toContainText('run the extract phase first');
    await expect(page.locator('#pipeline-results .pipeline-extract')).toHaveCount(0);
});

test('Process inbox extracts, plans, confirms the plan summary, then applies as an inbox run', async ({app, page}) => {
    await app.open({data: withInbox()});
    await app.tab('Library pipeline');
    await page.locator('#pipeline-inbox-folder').fill('/synthetic/inbox2');
    await page.getByRole('button', {name: 'Process inbox…'}).click();
    await app.called('ApplyLibraryPipeline');
    const [extractCall] = await app.calls('ExtractInbox');
    expect(extractCall.args[0]).toEqual({inbox_folder: '/synthetic/inbox2', library_folder: '/synthetic/xci', dry_run: false});
    const [plan] = await app.calls('PlanLibraryPipeline');
    const [apply] = await app.calls('ApplyLibraryPipeline');
    for (const call of [plan, apply]) {
        expect(call.args[0]).toMatchObject({inbox_run: true, extract: false, inbox_folder: '/synthetic/inbox2', library_folder: '/synthetic/xci'});
    }
    expect(Array.isArray(apply.args[0].selected_actions)).toBe(true);
    const confirms = await app.calls('ConfirmLibraryPipeline');
    expect(confirms).toHaveLength(1);
    expect(confirms[0].args[0]).toContain('1 merge into XCI');
    // Order: extract, then plan, then apply.
    const order = await page.evaluate(() => window.__slmTest.calls.map(call => call.name).filter(name => /Extract|Plan|Apply/.test(name)));
    expect(order).toEqual(['ExtractInbox', 'PlanLibraryPipeline', 'ApplyLibraryPipeline']);
    await expect(page.locator('#pipeline-results .pipeline-headline')).toHaveText(/^Applied: /);
    await expect(page.locator('#pipeline-results .pipeline-extract summary')).toContainText('1 extracted');
});

test('Process inbox: declining the confirmation applies nothing; cancel works during the extract', async ({app, page}) => {
    await app.open({data: withInbox(), responses: {ConfirmLibraryPipeline: [{result: false}]}});
    await app.tab('Library pipeline');
    await page.getByRole('button', {name: 'Process inbox…'}).click();
    await app.called('ConfirmLibraryPipeline');
    expect(await app.calls('ApplyLibraryPipeline')).toHaveLength(0);
    await expect(page.locator('#pipeline-results .pipeline-extract')).toBeVisible();

    await app.queue('ExtractInbox', [{defer: 'extract'}]);
    await page.getByRole('button', {name: 'Extract archives'}).click();
    await app.called('ExtractInbox', 2);
    const cancel = page.getByRole('button', {name: 'Cancel library pipeline'});
    await expect(cancel).toBeVisible();
    await cancel.click();
    await app.called('CancelLibraryPipeline');
    await app.resolve('extract');
    await expect(cancel).toBeHidden();
});

test('Settings saves and starts the Inbox folders', async ({app, page}) => {
    await app.open({data: withPipeline()});
    await app.tab('Settings');
    await page.locator('#settings-pipeline-inbox').fill('/synthetic/inbox');
    await app.queue('SelectFolder', [{result: '/synthetic/xci'}]);
    await page.locator('[data-settings-folder-target="pipeline_library_folder"]').click();
    await expect(page.locator('#settings-pipeline-library')).toHaveValue('/synthetic/xci');
    await page.locator('#settings-form').getByRole('button', {name: 'Save settings', exact: true}).click();
    await app.called('SaveSettings');
    const saved = (await app.calls('SaveSettings'))[0].args[0].library_pipeline;
    expect(saved).toEqual({...pipeline.pipelineSettings, ...pipeline.inboxFolders});
    await app.tab('Library pipeline');
    await expect(page.locator('#pipeline-inbox-folder')).toHaveValue('/synthetic/inbox');
});
