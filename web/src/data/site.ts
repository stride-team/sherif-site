export const contacts = {
  name: 'Шериф Плюс',
  legal: 'Охранно-детективное агентство «Шериф Плюс»',
  phones: [
    { label: '+996 709 04 04 44', href: 'tel:+996709040444' },
    { label: '+996 556 49 49 16', href: 'tel:+996556494916' },
  ],
  whatsapp: '996709040444',
  email: 'vip.sherifplus@mail.ru',
  address: 'Бишкек, ул.\u00a0Молдокулова, 10/2',
  map: 'https://2gis.kg/bishkek/firm/70000001033761817',
  instagram: 'https://www.instagram.com/sherif.kg/',
};

export const wa = (text: string) => `https://wa.me/${contacts.whatsapp}?text=${encodeURIComponent(text)}`;

export const services = [
  { n: '01', slug: 'lichnaya-ohrana', title: 'Личная охрана',
    message: 'Здравствуйте! Интересует личная охрана. Когда можно обсудить условия?' },
  { n: '02', slug: 'ohrana-imushchestva', title: 'Охрана имущества',
    message: 'Здравствуйте! Хочу обсудить охрану имущества. Когда можно поговорить?' },
  { n: '03', slug: 'inkassaciya', title: 'Инкассация',
    message: 'Здравствуйте! Интересует инкассация для организации. Как обсудить условия?' },
] as const;

export const generalMsg = 'Здравствуйте! Хочу обсудить задачу по охране. С кем можно связаться?';

export const serviceRoutes: Readonly<Record<string, string>> = {
  'lichnaya-ohrana': '/services/personal-security/',
  'ohrana-imushchestva': '/services/property-security/',
  'inkassaciya': '/services/cash-in-transit/',
};
