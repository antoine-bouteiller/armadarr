<script module lang="ts">
  import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, fn, userEvent, waitFor, within } from 'storybook/test'

  import Toaster from '@/components/ui/feedback/toast/toaster.svelte'
  import { ErrorDetailSchema } from '@/gen/armadarr/v1/errors_pb'
  import { SubtitleTranslationService } from '@/gen/armadarr/v1/subtitle_translation_pb'
  import type { UpdateTranslationSettingsRequest } from '@/gen/armadarr/v1/subtitle_translation_pb'

  import SubtitleTranslation from './subtitle-translation.svelte'

  const { Story } = defineMeta({ component: SubtitleTranslation, parameters: { layout: 'padded' }, title: 'Settings/Subtitle Translation' })
  const initial = { geminiApiKeySet: false, geminiModel: '', geminiPriority: 0, googleWebPriority: 0 }
  let settings = initial
  const save = fn(({ geminiApiKey, geminiModel, geminiPriority, googleWebPriority }: UpdateTranslationSettingsRequest) => {
    settings = {
      geminiApiKeySet: geminiApiKey === undefined ? settings.geminiApiKeySet : geminiApiKey !== '',
      geminiModel,
      geminiPriority,
      googleWebPriority,
    }
    return { settings }
  })
  const client = createClient(
    SubtitleTranslationService,
    createRouterTransport((router) => {
      router.service(SubtitleTranslationService, {
        getTranslationSettings: () => ({ settings }),
        updateTranslationSettings: save,
      })
    })
  )
</script>

<Story
  asChild
  beforeEach={() => {
    settings = initial
  }}
  name="Disabled engines"
>
  <SubtitleTranslation {client} />
  <Toaster />
</Story>

<Story
  asChild
  beforeEach={() => {
    settings = { geminiApiKeySet: true, geminiModel: 'gemini-3.5-flash-lite', geminiPriority: 1, googleWebPriority: 2 }
  }}
  name="Configured engines"
>
  <SubtitleTranslation {client} />
  <Toaster />
</Story>

<Story
  name="Saving priorities preserves an untouched Gemini key and can explicitly remove it"
  tags={['!dev']}
  asChild
  beforeEach={() => {
    settings = initial
    save.mockClear()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const google = within(await canvas.findByRole('group', { name: 'Google Translate web' }))
    const gemini = within(canvas.getByRole('group', { name: 'Gemini' }))
    const googlePriority = google.getByRole('spinbutton', { name: 'Priority' })
    const geminiPriority = gemini.getByRole('spinbutton', { name: 'Priority' })
    const model = gemini.getByLabelText('Model')
    const key = gemini.getByLabelText('API key')
    const submit = canvas.getByRole('button', { name: 'Save' })
    const setPriority = async (input: HTMLElement, value: string) => {
      await userEvent.clear(input)
      await userEvent.type(input, value)
    }
    await expect(canvas.getByText(/72 hours.*subtitle text.*may incur charges/i)).toBeVisible()
    await expect(googlePriority).toHaveValue(0)
    await expect(geminiPriority).toHaveValue(0)
    await expect(key).toHaveAttribute('type', 'password')
    await setPriority(googlePriority, '2')
    await setPriority(geminiPriority, '1')
    await userEvent.click(submit)
    await expect(await canvas.findByRole('alert')).toHaveTextContent('Gemini needs a model and an API key.')
    await expect(save).not.toHaveBeenCalled()
    await userEvent.type(model, 'fixture-model')
    await userEvent.type(key, 'fixture-key')
    await userEvent.click(submit)
    const removeKey = await gemini.findByRole('checkbox', { name: 'Remove saved API key' })
    await expect(save.mock.lastCall?.[0]).toMatchObject({
      geminiApiKey: 'fixture-key',
      geminiModel: 'fixture-model',
      geminiPriority: 1,
      googleWebPriority: 2,
    })
    await expect(key).toHaveValue('')
    await expect(removeKey).not.toBeChecked()

    await setPriority(googlePriority, '1')
    await userEvent.click(submit)
    await expect(await canvas.findByRole('alert')).toHaveTextContent('Enabled engines need different priorities.')
    await expect(save).toHaveBeenCalledTimes(1)
    await setPriority(geminiPriority, '2')
    save.mockImplementationOnce(() => {
      throw new ConnectError('raw server text', Code.InvalidArgument, undefined, [
        { desc: ErrorDetailSchema, value: { reason: 'subtitle_translation_settings_invalid' } },
      ])
    })
    await userEvent.click(submit)
    await expect(await canvas.findByRole('alert')).toHaveTextContent('Check the translation priorities, Gemini model and API key.')
    await expect(model).toHaveValue('fixture-model')
    await userEvent.click(submit)
    await waitFor(() => expect(canvas.queryByRole('alert')).toBeNull())
    await expect(save.mock.lastCall?.[0]).toMatchObject({ geminiModel: 'fixture-model', geminiPriority: 2, googleWebPriority: 1 })
    await expect(save.mock.lastCall?.[0].geminiApiKey).toBeUndefined()

    await userEvent.click(removeKey)
    await userEvent.click(submit)
    await expect(await canvas.findByRole('alert')).toHaveTextContent('Gemini needs a model and an API key.')
    await expect(save).toHaveBeenCalledTimes(3)
    await setPriority(geminiPriority, '0')
    await userEvent.click(submit)
    await waitFor(() => expect(gemini.queryByRole('checkbox', { name: 'Remove saved API key' })).toBeNull())
    await expect(save.mock.lastCall?.[0]).toMatchObject({ geminiApiKey: '', geminiPriority: 0, googleWebPriority: 1 })
    await expect(geminiPriority).toHaveValue(0)
  }}
>
  <SubtitleTranslation {client} />
</Story>
