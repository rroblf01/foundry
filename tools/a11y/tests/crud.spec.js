const { test, expect } = require('@playwright/test');
const { AxeBuilder } = require('@axe-core/playwright');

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

test('public CRUD list, validation, create, search, edit and delete are accessible', async ({ page, request }) => {
  const stamp = Date.now();
  const title = `Public CRUD ${stamp}`;
  const slug = `public-crud-${stamp}`;

  await page.goto('/posts/');
  await expect(page.getByRole('heading', { name: 'Posts', level: 1 })).toBeVisible();
  await assertAccessible(page, 'public crud list');

  // CSRF protection rejects a forged form post without a token.
  const forged = await request.post('/posts/add/', {
    form: { Title: 'Forged', Slug: `forged-${stamp}` },
  });
  expect(forged.status()).toBe(403);

  await page.getByRole('link', { name: 'Add post' }).click();
  await expect(page).toHaveURL(/\/posts\/add\/$/);
  await expect(page.locator('input[name="csrfmiddlewaretoken"]')).toHaveCount(1);
  await assertAccessible(page, 'public crud add form');

  // The required attribute makes the browser hold back an empty submission.
  await page.getByRole('button', { name: 'Save' }).click();
  expect(await page.getByLabel('Title').evaluate((input) => input.validity.valueMissing)).toBe(true);

  // Without that check the server re-renders with accessible validation errors.
  await page.locator('main form').evaluate((form) => { form.noValidate = true; });
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page).toHaveURL(/\/posts\/add\/$/);
  await expect(page.getByText('This field is required.').first()).toBeVisible();
  await assertAccessible(page, 'public crud invalid form');

  await page.getByLabel('Title').fill(title);
  await page.getByLabel('Slug').fill(slug);
  await page.getByLabel('Body').fill('Accessible CRUD smoke test body.');
  await page.getByLabel('Published').check();
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page).toHaveURL(/\/posts\/$/);
  await expect(page.getByRole('link', { name: title }).first()).toBeVisible();
  await assertAccessible(page, 'public crud list after create');

  // Server-side search filters the list.
  await page.getByLabel('Search posts').fill(slug);
  await page.getByRole('button', { name: 'Search' }).click();
  await expect(page.getByRole('link', { name: title }).first()).toBeVisible();

  await page.getByRole('link', { name: title }).first().click();
  await expect(page).toHaveURL(/\/posts\/\d+\/$/);
  await assertAccessible(page, 'public crud detail');
  const detailUrl = page.url();

  await page.getByRole('link', { name: 'Edit' }).click();
  await expect(page).toHaveURL(/\/edit\/$/);
  await assertAccessible(page, 'public crud edit form');
  const updated = `${title} edited`;
  await page.getByLabel('Title').fill(updated);
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page).toHaveURL(detailUrl);
  await expect(page.getByRole('heading', { name: updated, level: 1 })).toBeVisible();

  await page.getByRole('link', { name: 'Delete' }).click();
  await expect(page).toHaveURL(/\/delete\/$/);
  await expect(page.getByRole('heading', { name: `Delete ${updated}?` })).toBeVisible();
  await assertAccessible(page, 'public crud delete confirmation');
  await page.getByRole('button', { name: 'Delete' }).click();
  await expect(page).toHaveURL(/\/posts\/$/);
  await expect(page.getByRole('link', { name: updated })).toHaveCount(0);
});
