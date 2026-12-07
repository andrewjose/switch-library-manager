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
    await expect(results.locator('.pipeline-actions tbody tr')).toHaveCount(3);
    await expect(results.locator('tr[data-action-id="3"]')).toContainText('padding is not all 0xFF');
    await expect(results.locator('.pipeline-space')).toContainText('OK');
    await expect(results.locator('.pipeline-archives')).toContainText('Cobalt Quest.zip');
    await expect(results.locator('.pipeline-warnings')).toContainText('archive(s) will be unpacked first');
    await expect(results.locator('.pipeline-skipped summary')).toHaveText('Skipped files (1)');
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
    await expect(page.locator('#pipeline-results .pipeline-actions .badge.text-bg-success')).toHaveCount(2);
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
    await expect(page.locator('#pipeline-results')).toContainText('Nothing to do.');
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
            await expect(page.locator('#pipeline-results .pipeline-actions')).toBeVisible();
            await expect(page.getByRole('tab', {name: 'Library pipeline', exact: true})).toBeVisible();
            await page.screenshot({path: test.info().outputPath(`pipeline-${theme}-${size.width}.png`), fullPage: true});
        });
    }
}
