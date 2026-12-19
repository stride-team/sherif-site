import guard from '../assets/photos/guard.jpg';
import personalProtection from '../assets/photos/service-personal-protection.jpg';
import propertySecurity from '../assets/photos/service-property-security.jpg';
import cashInTransit from '../assets/photos/service-cash-in-transit.jpg';
import dogWater from '../assets/photos/ig-dog-water.jpg';
import dogLake from '../assets/photos/ig-dog-lake.jpg';
import dogPortrait from '../assets/photos/ig-dog-portrait.jpg';
import dogCollar from '../assets/photos/ig-dog-collar.jpg';
import dogPuppy from '../assets/photos/ig-dog-puppy.jpg';
import k9Training from '../assets/photos/ig-k9-training.jpg';
import dogRock from '../assets/photos/ig-dog-rock.jpg';
import dogSnow from '../assets/photos/ig-dog-snow.jpg';
import k9Handler from '../assets/photos/ig-k9-handler.jpg';
import carDog from '../assets/photos/ig-car-dog.jpg';
import carSuv from '../assets/photos/ig-car-suv.jpg';
import carHummerTeam from '../assets/photos/ig-car-hummer-team.jpg';
import carHummer from '../assets/photos/ig-car-hummer.jpg';
import teamUniform from '../assets/photos/ig-team-uniform.jpg';
import teamHelmets from '../assets/photos/ig-team-helmets.jpg';
import teamLine from '../assets/photos/ig-team-line.jpg';

export const photos = { guard, teamLine, teamUniform, carHummer, carHummerTeam, carSuv, carDog, k9Handler, dogLake };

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

export type Service = {
  n: string;
  slug: string;
  title: string;
  lines: [string, string];
  short: string;
  lead: string;
  cardPhoto: ImageMetadata;
  photo: ImageMetadata;
  pos: string;
  points: string[];
  factors: string[];
  details: { h: string; p: string }[];
  message: string;
  gallery: { src: ImageMetadata; alt: string }[];
  seo: { title: string; description: string };
};

export const services: Service[] = [
  {
    n: '01',
    slug: 'lichnaya-ohrana',
    title: 'Личная охрана',
    lines: ['Личная', 'охрана'],
    short: 'Телохранители и сопровождение в поездках и на встречах.',
    lead: 'Сопровождение для частных клиентов и их близких. Для начала достаточно обозначить задачу: имена и маршруты обсуждаются только лично.',
    cardPhoto: personalProtection,
    photo: guard,
    pos: '',
    points: ['Телохранители', 'Сопровождение в поездках и на встречах', 'Разовый или постоянный формат — по согласованию'],
    factors: ['Срок и частота сопровождения', 'Число сотрудников', 'Формат работы'],
    details: [
      { h: 'Формат', p: 'На одну встречу или на регулярной основе? Специалист подскажет, какой формат подойдёт для ваших планов.' },
      { h: 'Продолжительность', p: 'Для первого разговора достаточно примерного срока. Имена и маршруты можно обсудить позже, лично.' },
      { h: 'Стоимость', p: 'Расчёт учитывает продолжительность, число сотрудников и пожелания к сопровождению.' },
    ],
    message: 'Здравствуйте! Интересует личная охрана. Когда можно обсудить детали?',
    gallery: [
      { src: carHummer, alt: 'Сотрудник агентства у автомобиля «Шериф Плюс»' },
      { src: carHummerTeam, alt: 'Группа сотрудников агентства у автомобиля' },
      { src: teamLine, alt: 'Сотрудники агентства' },
    ],
    seo: {
      title: 'Личная охрана и телохранители в Бишкеке — «Шериф Плюс»',
      description: 'Телохранители и сопровождение в Бишкеке: встречи, поездки, разовый или постоянный формат. Конфиденциально. Обсудите задачу по телефону или в WhatsApp.',
    },
  },
  {
    n: '02',
    slug: 'ohrana-imushchestva',
    title: 'Охрана имущества',
    lines: ['Охрана', 'имущества'],
    short: 'Частные и коммерческие объекты: дома, офисы, магазины и склады.',
    lead: 'Охрана частных и коммерческих объектов. Режим, число постов и обязанности сотрудников определяются с учётом объекта.',
    cardPhoto: propertySecurity,
    photo: teamUniform,
    pos: '',
    points: ['Частные дома', 'Офисы и магазины', 'Склады и коммерческие объекты'],
    factors: ['Тип объекта', 'Количество постов и режим', 'Задачи сотрудников'],
    details: [
      { h: 'Тип объекта', p: 'Назовите тип помещения: задачи для частного дома, офиса и магазина различаются.' },
      { h: 'Режим охраны', p: 'Определите, в какое время нужен пост и как организован доступ сотрудников и посетителей.' },
      { h: 'Расчёт', p: 'Обсудите число постов, график и обязанности охраны. Специалист уточнит, нужен ли осмотр объекта.' },
    ],
    message: 'Здравствуйте! Хочу обсудить охрану объекта. Когда можно поговорить?',
    gallery: [
      { src: carDog, alt: 'Служебная собака у автомобиля SHERIFF' },
      { src: k9Handler, alt: 'Кинолог агентства со служебной собакой' },
      { src: dogCollar, alt: 'Служебная собака на посту' },
    ],
    seo: {
      title: 'Охрана имущества в Бишкеке: дом, офис, магазин, склад — «Шериф Плюс»',
      description: 'Охрана частных домов, офисов, магазинов и складов в Бишкеке. Режим и число постов — под ваш объект. Запросите расчёт стоимости.',
    },
  },
  {
    n: '03',
    slug: 'inkassaciya',
    title: 'Инкассация',
    lines: ['Инкассация', 'для бизнеса'],
    short: 'Для одной торговой точки или целой сети.',
    lead: 'Инкассация для компаний: от одной торговой точки до сети. Условия, порядок передачи ценностей и ответственность сторон закрепляются договором.',
    cardPhoto: cashInTransit,
    photo: carSuv,
    pos: '',
    points: ['Одна торговая точка или сеть', 'Порядок передачи ценностей', 'Условия — по договору'],
    factors: ['Число точек', 'Частота обслуживания', 'Формат сотрудничества'],
    details: [
      { h: 'Обслуживание', p: 'Расскажите, идёт ли речь об одной торговой точке или о сети. Этого хватит для первого контакта.' },
      { h: 'Условия', p: 'Уточните порядок передачи ценностей, оформление документов и ответственность сторон.' },
      { h: 'Предложение', p: 'Запросите условия для вашей компании. Суммы, маршруты и время перевозки обсуждаются лично.' },
    ],
    message: 'Здравствуйте! Интересует инкассация для компании. Как обсудить условия?',
    gallery: [
      { src: carHummer, alt: 'Сотрудник агентства у автомобиля' },
      { src: teamLine, alt: 'Сотрудники агентства' },
      { src: teamHelmets, alt: 'Группа сотрудников в экипировке' },
    ],
    seo: {
      title: 'Инкассация в Бишкеке для бизнеса — «Шериф Плюс»',
      description: 'Инкассация для торговых точек и сетей в Бишкеке. Условия и порядок передачи ценностей — по договору. Обсудите сотрудничество.',
    },
  },
];

export const extra = ['Сопровождение грузов', 'Вооружённая охрана', 'Охранная сигнализация и видеонаблюдение', 'Детективные услуги'];

export type Tile = { src: ImageMetadata; cap: string; alt: string; size?: 'big' | 'tall' | 'wide' };
export const gallery: Tile[] = [
  { src: carHummerTeam, cap: 'Группа агентства', alt: 'Сотрудники агентства у автомобиля', size: 'big' },
  { src: dogLake, cap: 'К9 · на отдыхе', alt: 'Служебная собака отдыхает у озера' },
  { src: k9Handler, cap: 'Кинолог', alt: 'Кинолог агентства со служебной собакой', size: 'tall' },
  { src: dogPortrait, cap: 'К9 · малинуа', alt: 'Служебная собака породы малинуа' },
  { src: k9Training, cap: 'Тренировка К9', alt: 'Кинолог и собака на тренировке' },
  { src: dogWater, cap: 'К9 · тренировка', alt: 'Служебная собака у воды', size: 'wide' },
  { src: dogPuppy, cap: 'Щенок малинуа', alt: 'Щенок малинуа' },
  { src: carSuv, cap: 'Автомобиль SHERIFF', alt: 'Автомобиль агентства с логотипом' },
  { src: dogSnow, cap: 'К9 · зимняя смена', alt: 'Служебная собака на снегу' },
  { src: teamHelmets, cap: 'Экипировка', alt: 'Сотрудники в шлемах и экипировке' },
  { src: dogRock, cap: 'Служебная собака', alt: 'Служебная собака на скале' },
];

/** Короткая полоса фактов под первым экраном. */
export const features = [
  { h: 'По договору', p: 'Условия и обязанности сторон закреплены документально', icon: 'doc' },
  { h: 'Кинологическая служба', p: 'Служебные собаки и кинологи агентства', icon: 'k9' },
  { h: 'Конфиденциально', p: 'Детали задачи обсуждаются только лично', icon: 'lock' },
] as const;

/** Преимущества — без цифр, которые агентство не подтвердило. */
export const advantages = [
  { h: 'Конфиденциальность', p: 'Для первого контакта достаточно обозначить задачу. Имена, адреса и маршруты — только в личном разговоре.', icon: 'lock' },
  { h: 'Работа по договору', p: 'Условия сотрудничества и обязанности сторон закрепляются до начала работы.', icon: 'doc' },
  { h: 'Своя команда', p: 'Сотрудники агентства в форме и с экипировкой — без посредников.', icon: 'team' },
  { h: 'Кинологическая служба', p: 'Служебные собаки и кинологи для охраны объектов и выездов.', icon: 'k9' },
  { h: 'Автомобили агентства', p: 'Собственный транспорт с символикой SHERIFF для выездов и сопровождения.', icon: 'car' },
  { h: 'Расчёт под задачу', p: 'Состав сотрудников, режим и стоимость — под ваш объект или поездку.', icon: 'calc' },
] as const;

export const steps = [
  { h: 'Обращение', p: 'Звонок или сообщение в WhatsApp. Для начала достаточно обозначить задачу в общих чертах.' },
  { h: 'Обсуждение задачи', p: 'Уточняем формат, сроки и условия. Имена, адреса и маршруты — только в личном разговоре.' },
  { h: 'Подготовка предложения', p: 'Состав сотрудников, режим работы и стоимость — под вашу задачу.' },
  { h: 'Заключение договора', p: 'Фиксируем условия сотрудничества и обязанности сторон.' },
  { h: 'Начало охраны', p: 'Сотрудники приступают к работе в согласованное время.' },
];

export const generalMsg = 'Здравствуйте! Хочу обсудить задачу по охране. С кем можно связаться?';

