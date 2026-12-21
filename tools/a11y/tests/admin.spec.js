const { test, expect } = require('@playwright/test');
const { AxeBuilder } = require('@axe-core/playwright');

const credentials = {
  username: process.env.A11Y_USERNAME || 'admin',
  password: process.env.A11Y_PASSWORD || 'admin',
};

async function login(page) {
  await page.goto('/accounts/login/?next=/admin/');
  await page.getByLabel('Username').fill(credentials.username);
  await page.getByLabel('Password').fill(credentials.password);
  await page.getByRole('button', { name: 'Log in' }).click();
  await expect(page).toHaveURL(/\/admin\/?$/);
}

async function assertAccessible(page, label) {
  const results = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
    .analyze();
  const serious = results.violations.filter(
    (violation) => violation.impact === 'critical' || violation.impact === 'serious',
  );
  if (serious.length > 0) {
    for (const violation of serious) {
      console.error(`${label}: ${violation.id} — ${violation.help} (${violation.nodes.length} node(s))`);
      for (const node of violation.nodes) {
        console.error(`  ${node.target.join(' ')}`);
      }
    }
  }
  expect(serious, `${label} must not have critical or serious axe violations`).toEqual([]);
}

async function createPost(page, title, slug) {
  await page.goto('/admin/blog/post/add/');
  await page.getByLabel('Title').fill(title);
  await page.getByLabel('Slug').fill(slug);
  await page.getByLabel('Body').fill('Body for the accessibility smoke test.');
  await page.getByLabel('Published').check();
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page).toHaveURL(/\/admin\/blog\/post\/?$/);
  await expect(page.getByRole('link', { name: title }).first()).toBeVisible();
}

test('dashboard has landmarks, a working skip link and no axe violations', async ({ page }) => {
  await login(page);
  await expect(page.locator('main#main')).toBeVisible();

  await page.keyboard.press('Tab');
  const focused = await page.evaluate(() => {
    const element = document.activeElement;
    return {
      tag: element ? element.tagName : '',
      text: element ? element.textContent.trim() : '',
    };
  });
  expect(focused.tag).toBe('A');
  expect(focused.text).toContain('Skip to content');

  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/#main$/);

  await assertAccessible(page, 'dashboard');
});

test('add, change and history pages are accessible', async ({ page }) => {
  await login(page);
  const title = `A11y smoke ${Date.now()}`;
  const slug = `a11y-smoke-${Date.now()}`;

  await page.goto('/admin/blog/post/add/');
  await assertAccessible(page, 'add post');
  await page.getByLabel('Title').fill(title);
  await page.getByLabel('Slug').fill(slug);
  await page.getByLabel('Body').fill('Body for the accessibility smoke test.');
  await page.getByLabel('Published').check();
  await page.getByRole('button', { name: 'Save', exact: true }).click();

  await expect(page).toHaveURL(/\/admin\/blog\/post\/?$/);
  await assertAccessible(page, 'changelist');

  await page.getByRole('link', { name: title }).first().click();
  await expect(page).toHaveURL(/\/change\/$/);
  await assertAccessible(page, 'change post');

  await page.locator('main a[href$="/history/"]').click();
  await expect(page).toHaveURL(/\/history\/$/);
  await assertAccessible(page, 'object history');
});

test('changelist controls and delete confirmation are accessible', async ({ page }) => {
  await login(page);
  const title = `A11y actions ${Date.now()}`;
  await createPost(page, title, `a11y-actions-${Date.now()}`);

  await page.getByLabel('Search').fill(title);
  await page.getByRole('button', { name: 'Apply' }).click();
  await expect(page.getByRole('link', { name: title }).first()).toBeVisible();

  await page.getByLabel('Published').selectOption('true');
  await page.getByRole('button', { name: 'Apply' }).click();
  await expect(page.getByRole('link', { name: title }).first()).toBeVisible();

  await page.getByRole('checkbox', { name: /Select row/ }).first().check();
  await page.getByLabel('Action').selectOption('delete_selected');
  await page.getByRole('button', { name: 'Go' }).click();

  await expect(page.getByText(/Are you sure you want to run/)).toBeVisible();
  await assertAccessible(page, 'delete confirmation');

  await page.getByRole('link', { name: 'Cancel' }).click();
  // Cancel preserves the active changelist filters.
  await expect(page).toHaveURL(/\/admin\/blog\/post\/\?/);
  await expect(page.getByLabel('Search')).toHaveValue(title);
});
