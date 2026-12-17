import { expect, request, test, type Page } from '@playwright/test'
import { TestApp } from './support'

const PNG = Buffer.from([
  0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
  0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
])

async function login(page: Page, baseURL: string, loginValue: string, password: string) {
  await page.goto(baseURL + '/login')
  await page.getByLabel('Логин').fill(loginValue)
  await page.getByLabel('Пароль').fill(password)
  await page.getByRole('button', { name: 'Войти' }).click()
  await expect(page.getByRole('heading', { name: 'Общая комната' })).toBeVisible()
}

async function createInvite(adminPage: Page, baseURL: string): Promise<string> {
  await adminPage.goto(baseURL + '/admin')
  await expect(adminPage.getByRole('heading', { name: 'Администрирование' })).toBeVisible()
  await adminPage.getByRole('button', { name: 'Создать приглашение' }).click()
  const link = adminPage.locator('code.invite-link').last()
  await expect(link).toBeVisible()
  return (await link.textContent())!.trim()
}

test('end-to-end team chat flow', async ({ browser }) => {
  const app = await TestApp.create()
  const adminContext = await browser.newContext()
  const bobContext = await browser.newContext()
  try {
    app.bootstrapAdmin('admin', 'Admin', 'correct horse battery')
    await app.start()
    const adminPage = await adminContext.newPage()
    const bobPage = await bobContext.newPage()
    await login(adminPage, app.url, 'admin', 'correct horse battery')

    const inviteUrl = await createInvite(adminPage, app.url)
    await bobPage.goto(inviteUrl)
    await expect(bobPage.getByRole('heading', { name: 'Регистрация' })).toBeVisible()
    await bobPage.getByLabel('Логин').fill('bob')
    await bobPage.getByLabel('Отображаемое имя').fill('Bob')
    await bobPage.getByLabel('Пароль', { exact: true }).fill('correct horse battery')
    await bobPage.getByLabel('Повторите пароль').fill('correct horse battery')
    await bobPage.getByRole('button', { name: 'Создать аккаунт' }).click()
    await expect(bobPage.getByRole('heading', { name: 'Общая комната' })).toBeVisible()

    await adminPage.goto(app.url + '/chat/general')
    await expect(adminPage.getByLabel('Bob: онлайн').first()).toBeVisible({ timeout: 5000 })

    await bobPage.getByLabel('Текст сообщения').fill('Hello general')
    await bobPage.getByRole('button', { name: 'Отправить' }).click()
    await expect(adminPage.locator('article', { hasText: 'Hello general' })).toBeVisible()

    await adminPage.getByRole('button', { name: 'Написать Bob' }).click()
    await expect(adminPage.getByRole('heading', { name: 'Bob' })).toBeVisible()
    await adminPage.getByLabel('Текст сообщения').fill('Private hello')
    await adminPage.getByRole('button', { name: 'Отправить' }).click()
    await expect(adminPage.locator('article', { hasText: 'Private hello' })).toBeVisible()

    await expect(bobPage.getByRole('button', { name: 'Диалог с Admin' })).toBeVisible({ timeout: 5000 })
    await bobPage.getByRole('button', { name: 'Диалог с Admin' }).click()
    await expect(bobPage.getByRole('heading', { name: 'Admin' })).toBeVisible()
    await expect(bobPage.locator('article', { hasText: 'Private hello' })).toBeVisible()
    await bobPage.getByLabel('Текст сообщения').fill('Hi admin')
    await bobPage.getByRole('button', { name: 'Отправить' }).click()
    await expect(adminPage.locator('article', { hasText: 'Hi admin' })).toBeVisible()

    await bobPage.getByLabel('Текст сообщения').fill('typing...')
    await expect(adminPage.getByText('Bob печатает…')).toBeVisible({ timeout: 5000 })
    await bobPage.getByLabel('Текст сообщения').fill('')

    await adminPage.locator('input[type="file"]').setInputFiles({ name: 'pic.png', mimeType: 'image/png', buffer: PNG })
    await adminPage.getByLabel('Текст сообщения').fill('photo')
    await adminPage.getByRole('button', { name: 'Отправить' }).click()
    const image = adminPage.locator('article img[alt="pic.png"]').last()
    await expect(image).toBeVisible()
    await expect(bobPage.locator('article img[alt="pic.png"]').last()).toBeVisible()

    const bobPhotoArticle = bobPage.getByRole('article').filter({ hasText: 'photo' }).last()
    await bobPhotoArticle.hover()
    await bobPhotoArticle.getByRole('button', { name: 'Реакция' }).click()
    await bobPhotoArticle.getByRole('button', { name: /Поставить реакцию 👍/ }).click()
    await expect(bobPhotoArticle.getByRole('button', { name: /Убрать реакцию 👍/ })).toBeVisible()

    const adminPhotoArticle = adminPage.getByRole('article').filter({ hasText: 'photo' }).last()
    await adminPhotoArticle.getByRole('button', { name: 'Редактировать' }).click()
    await adminPhotoArticle.getByLabel('Редактировать сообщение').fill('photo edited')
    await adminPhotoArticle.getByRole('button', { name: 'Сохранить' }).click()
    await expect(bobPage.locator('article', { hasText: 'photo edited' })).toBeVisible()
    await expect(bobPage.getByText('изменено')).toBeVisible()

    const adminEditedArticle = adminPage.getByRole('article').filter({ hasText: 'photo edited' }).last()
    await adminEditedArticle.getByRole('button', { name: 'Удалить' }).click()
    await adminEditedArticle.getByRole('button', { name: 'Подтвердить удаление' }).click()
    await expect(adminPage.getByText('Сообщение удалено').last()).toBeVisible()
    await expect(bobPage.getByText('Сообщение удалено').last()).toBeVisible()

    await app.restart()
    await adminPage.reload()
    await expect(adminPage.getByRole('heading', { name: 'Bob' })).toBeVisible({ timeout: 7000 })
    await expect(adminPage.locator('article', { hasText: 'Hi admin' })).toBeVisible()
    await adminPage.goto(app.url + '/chat/general')
    await expect(adminPage.locator('article', { hasText: 'Hello general' })).toBeVisible()

    await adminPage.goto(app.url + '/admin')
    const bobRow = adminPage.locator('tr', { hasText: 'bob' })
    await bobRow.getByRole('button', { name: 'Отключить' }).click()
    await adminPage.getByRole('button', { name: 'Подтвердить отключение' }).click()
    await expect(adminPage.locator('tr', { hasText: 'bob' })).toContainText('отключён')
    await bobPage.goto(app.url + '/chat/general')
    await expect(bobPage.getByRole('heading', { name: 'Вход' })).toBeVisible()
  } finally {
    await adminContext.close()
    await bobContext.close()
    await app.cleanup()
  }
})

test('private access controls, invite replay and hostile markdown', async ({ browser }) => {
  const app = await TestApp.create()
  try {
    app.bootstrapAdmin('admin', 'Admin', 'correct horse battery')
    await app.start()
    const adminApi = await request.newContext({ baseURL: app.url })
    const bobApi = await request.newContext({ baseURL: app.url })
    const carolApi = await request.newContext({ baseURL: app.url })
    expect((await adminApi.post('/api/auth/login', { data: { login: 'admin', password: 'correct horse battery' } })).status()).toBe(200)

    const inviteRes = await adminApi.post('/api/admin/invites')
    expect(inviteRes.status()).toBe(201)
    const invite = await inviteRes.json() as { token: string; registration_url: string }
    const inviteToken = new URL(invite.registration_url).searchParams.get('invite')!
    const regBob = await bobApi.post('/api/auth/register', {
      data: { invite_token: inviteToken, login: 'bob', display_name: 'Bob', password: 'correct horse battery' },
    })
    expect(regBob.status()).toBe(200)
    const replay = await request.newContext({ baseURL: app.url })
    const replayRes = await replay.post('/api/auth/register', {
      data: { invite_token: inviteToken, login: 'replay', display_name: 'Replay', password: 'correct horse battery' },
    })
    expect(replayRes.status()).toBe(400)
    await replay.dispose()

    const invite2 = await (await adminApi.post('/api/admin/invites')).json() as { token: string }
    const regCarol = await carolApi.post('/api/auth/register', {
      data: { invite_token: invite2.token, login: 'carol', display_name: 'Carol', password: 'correct horse battery' },
    })
    expect(regCarol.status()).toBe(200)

    const users = await (await adminApi.get('/api/admin/users')).json() as { users: Array<{ id: number; login: string }> }
    const carolID = users.users.find((u) => u.login === 'carol')!.id
    const directRes = await bobApi.post('/api/conversations/direct', { data: { user_id: carolID } })
    expect(directRes.status()).toBe(200)
    const direct = await directRes.json() as { conversation: { id: number } }
    const createRes = await bobApi.post(`/api/conversations/${direct.conversation.id}/messages`, {
      multipart: {
        body: 'secret',
        files: { name: 'secret.png', mimeType: 'image/png', buffer: PNG },
      },
    })
    expect(createRes.status()).toBe(200)
    const created = await createRes.json() as { message: { attachments: Array<{ id: number }> } }
    const attachmentID = created.message.attachments[0].id

    expect((await adminApi.get(`/api/conversations/${direct.conversation.id}/messages`)).status()).toBe(404)
    expect((await adminApi.get(`/api/attachments/${attachmentID}`)).status()).toBe(404)

    const context = await browser.newContext()
    const page = await context.newPage()
    await login(page, app.url, 'admin', 'correct horse battery')
    await page.getByLabel('Текст сообщения').fill('<img src=x onerror="window.__xss=1"> <script>window.__xss=2</script> [bad](javascript:alert(1))')
    await page.getByRole('button', { name: 'Отправить' }).click()
    await expect(page.locator('a[href^="javascript"]')).toHaveCount(0)
    expect(await page.evaluate(() => (window as unknown as { __xss?: number }).__xss)).toBeUndefined()
    await context.close()
    await adminApi.dispose()
    await bobApi.dispose()
    await carolApi.dispose()
  } finally {
    await app.cleanup()
  }
})

test('mobile layout and keyboard send', async ({ browser }) => {
  const app = await TestApp.create()
  const context = await browser.newContext({ viewport: { width: 375, height: 800 } })
  try {
    app.bootstrapAdmin('admin', 'Admin', 'correct horse battery')
    await app.start()
    const page = await context.newPage()
    await login(page, app.url, 'admin', 'correct horse battery')
    await page.getByRole('button', { name: 'Чаты' }).click()
    await page.getByRole('button', { name: 'Общая комната' }).click()
    await page.getByLabel('Текст сообщения').fill('keyboard message')
    await page.getByRole('button', { name: 'Отправить' }).focus()
    await page.keyboard.press('Enter')
    await expect(page.locator('article', { hasText: 'keyboard message' })).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1)).toBe(true)
  } finally {
    await context.close()
    await app.cleanup()
  }
})
