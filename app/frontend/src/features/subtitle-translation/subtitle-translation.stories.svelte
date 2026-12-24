<script module lang="ts">
  import { create } from '@bufbuild/protobuf'
  import { timestampFromDate } from '@bufbuild/protobuf/wkt'
  import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, fn, userEvent, waitFor, within } from 'storybook/test'

  import { IssueService } from '@/gen/armadarr/v1/issues_pb'
  import {
    SubtitleTranslationService,
    TranslationProviderFailure,
    TranslationProviderKind,
    TranslationProviderSchema,
  } from '@/gen/armadarr/v1/subtitle_translation_pb'
  import type { UpdateTranslationProviderRequest } from '@/gen/armadarr/v1/subtitle_translation_pb'

  import SubtitleTranslation from './subtitle-translation.svelte'

  const { Story } = defineMeta({ component: SubtitleTranslation, parameters: { layout: 'padded' }, title: 'Settings/Subtitle Translation' })
  const gemini = create(TranslationProviderSchema, { kind: TranslationProviderKind.GEMINI, name: 'Gemini' })
  const google = create(TranslationProviderSchema, { kind: TranslationProviderKind.GOOGLE_TRANSLATE, name: 'Google Translate' })
  const configured = create(TranslationProviderSchema, { ...gemini, enabled: true, hasApiKey: true, model: 'gemini-3.5-flash-lite' })

  const stub = (seed = [gemini, google], failure = TranslationProviderFailure.UNSPECIFIED) => {
    let providers = [...seed]
    const update = fn(({ apiKeyChange, enabled, kind, model }: UpdateTranslationProviderRequest) => {
      const previous = providers.find((row) => row.kind === kind)
      if (!previous) {
        throw new ConnectError('Unknown fixture provider', Code.InvalidArgument)
      }
      const cleared = apiKeyChange.case === 'clearApiKey'
      const provider = create(TranslationProviderSchema, {
        ...previous,
        enabled: !cleared && (enabled ?? previous.enabled),
        hasApiKey: !cleared && (apiKeyChange.case === 'apiKey' || previous.hasApiKey),
        model: model ?? previous.model,
      })
      providers = providers.map((row) => (row.kind === kind ? provider : row))
      return { provider }
    })
    const client = createClient(
      SubtitleTranslationService,
      createRouterTransport((router) => {
        router.service(SubtitleTranslationService, {
          getTranslationProviderStats: ({ days }) => ({
            stats: [
              { failures: 1n, kind: TranslationProviderKind.GEMINI, meanResponse: { nanos: 820_000_000 }, translations: BigInt(days) },
              { kind: TranslationProviderKind.GOOGLE_TRANSLATE },
            ],
          }),
          listTranslationProviders: () => ({ providers }),
          testTranslationProvider: () => ({ elapsed: { nanos: 410_000_000 }, failure }),
          updateTranslationProvider: update,
        })
      })
    )
    return {
      client,
      reset: () => {
        providers = [...seed]
        update.mockClear()
      },
      update,
    }
  }
  const settings = stub()
  const refused = stub([configured, google], TranslationProviderFailure.UNAUTHORIZED)
  const health = stub([
    create(TranslationProviderSchema, { ...configured, backoffUntil: timestampFromDate(new Date(Date.now() + 10 * 60 * 1000)) }),
    create(TranslationProviderSchema, { ...google, enabled: true }),
  ])
  const issues = createClient(
    IssueService,
    createRouterTransport((router) => {
      router.service(IssueService, {
        listIssues: () => ({
          issues: [
            {
              id: 12,
              params: { failure: 'rate_limited', name: 'Gemini' },
              reason: 'subtitle_provider_failing',
              scope: 'provider/gemini',
              source: 'subtitles.translation',
            },
          ],
        }),
      })
    })
  )
</script>

<Story
  asChild
  name="Statistics periods and test result"
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = within(await canvas.findByRole('listitem', { name: 'Gemini' }))
    const translations = () => row.getByText('Translations', { selector: 'dt' }).nextElementSibling
    await waitFor(() => expect(translations()).toHaveTextContent(/^7$/))
    await userEvent.click(canvas.getByRole('button', { name: '30 days' }))
    await waitFor(() => expect(translations()).toHaveTextContent(/^30$/))
    await expect(row.getByText('820 ms')).toBeVisible()
    await userEvent.click(row.getByRole('button', { name: 'Test Gemini' }))
    await expect(await row.findByRole('status')).toHaveTextContent('Unauthorized · 410 ms')
  }}
>
  <SubtitleTranslation client={refused.client} />
</Story>

<Story
  asChild
  name="Backoff, scoped issue and focus"
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const item = await canvas.findByRole('listitem', { name: 'Gemini' })
    const row = within(item)
    await expect(item).toHaveFocus()
    await expect(row.getByText('In backoff')).toBeVisible()
    await expect(await row.findByText('Gemini failed: too many requests.')).toBeVisible()
    await expect(within(canvas.getByRole('listitem', { name: 'Google Translate' })).queryByText('Needs attention')).toBeNull()
  }}
>
  <SubtitleTranslation client={health.client} {issues} target="gemini" />
</Story>

<Story
  asChild
  beforeEach={() => settings.reset()}
  name="Providers are enabled separately and the Gemini key is write-only"
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const advanced = async () => {
      await userEvent.click(canvas.getByRole('button', { name: 'Advanced settings for Gemini' }))
      return within(await canvas.findByRole('dialog', { name: 'Gemini advanced settings' }))
    }
    const geminiSwitch = await canvas.findByRole('switch', { name: 'Gemini enabled' })
    const googleSwitch = canvas.getByRole('switch', { name: 'Google Translate enabled' })
    await expect(geminiSwitch).toBeDisabled()
    await expect(canvas.getByText('API key and model required')).toBeVisible()
    await expect(canvas.queryByRole('button', { name: 'Advanced settings for Google Translate' })).toBeNull()
    await userEvent.click(googleSwitch)
    await waitFor(() => expect(googleSwitch).toBeChecked())
    await expect(geminiSwitch).not.toBeChecked()

    const first = await advanced()
    const key = first.getByLabelText('API key')
    await expect(key).toHaveAttribute('type', 'password')
    await userEvent.click(first.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(first.getByText('Enter a model.')).toBeVisible())
    await userEvent.type(first.getByLabelText('Model'), 'fixture-model')
    await userEvent.click(first.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(first.getByText('Enter an API key.')).toBeVisible())
    await expect(settings.update).toHaveBeenCalledTimes(1)
    await userEvent.type(key, 'fixture-key')
    await userEvent.click(first.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(geminiSwitch).toBeEnabled())
    await expect(geminiSwitch).not.toBeChecked()
    await expect(settings.update.mock.lastCall?.[0]).toMatchObject({
      apiKeyChange: { case: 'apiKey', value: 'fixture-key' },
      kind: TranslationProviderKind.GEMINI,
      model: 'fixture-model',
    })
    await expect(settings.update.mock.lastCall?.[0].enabled).toBeUndefined()

    await userEvent.click(geminiSwitch)
    await waitFor(() => expect(geminiSwitch).toBeChecked())
    await userEvent.click(googleSwitch)
    await waitFor(() => expect(googleSwitch).not.toBeChecked())
    await expect(geminiSwitch).toBeChecked()

    const second = await advanced()
    await expect(second.getByLabelText('API key')).toHaveValue('')
    await userEvent.type(second.getByLabelText('Model'), '-2')
    await userEvent.click(second.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(settings.update.mock.lastCall?.[0]).toMatchObject({ apiKeyChange: { case: undefined }, model: 'fixture-model-2' })

    const third = await advanced()
    await userEvent.click(third.getByRole('button', { name: 'Clear API key' }))
    await waitFor(() => expect(geminiSwitch).toBeDisabled())
    await expect(geminiSwitch).not.toBeChecked()
    await expect(settings.update.mock.lastCall?.[0]).toMatchObject({ apiKeyChange: { case: 'clearApiKey' } })
  }}
>
  <SubtitleTranslation client={settings.client} />
</Story>
