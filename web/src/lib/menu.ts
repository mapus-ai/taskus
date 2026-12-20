// The items of the bar (Header.svelte), as in templates/includes/site_bar.html
// and about_subbar.html of mapus (mapus#3312).
//
// The owner's rules of 20.12.2026:
// - a drop-down has no item that repeats the link of its top item: «О
//   проекте» itself leads to /about, so its drop-down starts with
//   «Возможности»;
// - the own menu of a section, its second row, shows all of its pages:
//   «Доска · Качество» under «Производство» («Верни раздел собственного меню
//   "Доска" в раздел "Производство"»).

export interface MenuItem {
  href: string;
  label: string;
}

// The drop-down of «О проекте»: the order of about_section in mapus.
export const aboutHref = "/about";
export const aboutItems: readonly MenuItem[] = [
  { href: "/about/features", label: "Возможности" },
  { href: "/terms", label: "Пользовательское соглашение" },
  { href: "/terms/paid-services-terms", label: "Условия платных услуг" },
  { href: "/privacy", label: "Персональные данные" },
];

// The second row of «Производство» under the base path of the build; section
// is the page of App.svelte the item marks as current.
export function productionItems(base: string): (MenuItem & { section: "board" | "quality" })[] {
  return [
    { href: base, label: "Доска", section: "board" },
    { href: `${base}/quality`, label: "Качество", section: "quality" },
  ];
}
