// The sections of the bar (Header.svelte), as in templates/includes/site_bar.html
// and about_subbar.html of mapus (mapus#3312). The bar is data: a new section
// or page is one line here, and the rules below hold for it by themselves.
//
// The owner's rules of 20.12.2026:
// - a section's own menu, its second row, shows all of its pages
//   («Верни раздел собственного меню "Доска" в раздел "Производство"»);
// - a drop-down has no item that repeats the link of its top item
//   («Для каждого вложенного меню убери отдельный пункт, который
//   соответствует ссылке меню верхнего уровня»);
// - the active section has no drop-down and no caret: its second row is its
//   menu already («При активном разделе "О проекте" — убрать дублирующее
//   вложенное меню. Сделать это системно на перспективу расширения меню»).

export interface MenuItem {
  href: string;
  label: string;
}

// Page is one page of a section; key names it for aria-current.
export interface Page extends MenuItem {
  key: string;
}

// Section is a top item of the bar with its pages (none: a plain link).
export interface Section extends MenuItem {
  key: string;
  pages: readonly Page[];
}

// currentSection is the section of the taskus pages: all of them are in it.
export const currentSection = "production";

// sections of the bar in order; the production pages live under the base
// path of the build, the others are absolute paths of mapus.
export function sections(base: string): Section[] {
  return [
    { key: "home", href: "/", label: "Главная", pages: [] },
    {
      key: currentSection,
      href: base,
      label: "Производство",
      pages: [
        { key: "board", href: base, label: "Задачи" },
        { key: "quality", href: `${base}/quality`, label: "Качество" },
        { key: "face", href: `${base}/face`, label: "Лицо" },
      ],
    },
    {
      // The order of about_section in mapus.
      key: "about",
      href: "/about",
      label: "О проекте",
      pages: [
        { key: "about", href: "/about", label: "О проекте" },
        { key: "features", href: "/about/features", label: "Возможности" },
        { key: "terms", href: "/terms", label: "Пользовательское соглашение" },
        { key: "paid_terms", href: "/terms/paid-services-terms", label: "Условия платных услуг" },
        { key: "privacy", href: "/privacy", label: "Персональные данные" },
      ],
    },
  ];
}

// dropdown is what the top item of a section lists on hover and focus: its
// pages without the one its own link leads to, and nothing for the active
// section (its second row) or a section of no other pages.
export function dropdown(section: Section, active: string): Page[] {
  if (section.key === active) {
    return [];
  }
  return section.pages.filter((p) => p.href !== section.href);
}

// secondRow is the own menu of the active section: all of its pages.
export function secondRow(all: readonly Section[], active: string): readonly Page[] {
  return all.find((s) => s.key === active)?.pages ?? [];
}
