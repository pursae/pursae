/**
 * Sample photos of the sector designs (patch 0041), from Unsplash like data.ts IMAGES (same URL
 * shape, so `sized()` can resize them). Only used as default content of new sections.
 */
const u = (id: string) => `https://images.unsplash.com/photo-${id}?auto=format&fit=crop&w=1400&q=80`

export const PHOTOS = {
  // Restaurant
  dinner: u('1414235077428-338989a2e8c0'),
  dining: u('1517248135467-4c7edcad34c4'),
  terrace: u('1559339352-11d035aa65de'),
  hall: u('1555396273-367ea4eb4db5'),
  spread: u('1504674900247-0877df9cc836'),
  salad: u('1540189549336-e6e99c3679fe'),
  pizza: u('1565299624946-b28f40a0ae38'),
  chef: u('1577219491135-ce391730fb2c'),
  prep: u('1551218808-94e220e084d2'),
  bowl: u('1546069901-ba9599a7e63c'),
  // Café
  latte: u('1495474472287-4d71bcdd2085'),
  cafeSign: u('1501339847302-ac426a4a7cbb'),
  cafe: u('1554118811-1e0d58224f24'),
  cups: u('1509042239860-f550ce710b93'),
  pourOver: u('1442512595331-e89e73853f31'),
  coffeeBar: u('1453614512568-c4024d13c247'),
  icedCoffee: u('1461023058943-07fcbe16d735'),
  pancakes: u('1567620905732-2d1ec7ab7445'),
  // Law
  justice: u('1589829545856-d10d557cf95f'),
  library: u('1505664194779-8beaceb93744'),
  signing: u('1521791055366-0d553872125f'),
  // Health
  reception: u('1519494026892-80bbd2d6fd0d'),
  doctor: u('1576091160399-112ba8d25d1d'),
  stethoscope: u('1532938911079-1b06ac7ceec7'),
  dental: u('1629909613654-28e377c37b09'),
  // Agency / portfolio
  pitch: u('1600880292203-757bb62b4baf'),
  highFive: u('1556761175-5973dc0f32e7'),
  teamwork: u('1522202176988-66273c2fd55f'),
  swatches: u('1558655146-9f40138edfeb'),
  sketching: u('1561070791-2526d30994b5'),
  charts: u('1460925895917-afdab827c52f'),
  interior: u('1586023492125-27b2c045efd7'),
  house: u('1600585154340-be6161a56a0c'),
  // Events
  audience: u('1540575467063-178a50c2df87'),
  hall2: u('1511578314322-379afb476865'),
  stage: u('1505373877841-8d25f7d46678'),
  mic: u('1475721027785-f74eccf877e2'),
  confetti: u('1492684223066-81342ee5ff30'),
  // Education
  lecture: u('1524178232363-1fb2b075b655'),
  apple: u('1503676260728-1c00da094a0b'),
  stacks: u('1427504494785-3a9ca7044f45'),
  books: u('1497633762265-9d179a990aa6'),
  // E-commerce
  watches: u('1523275335684-37898b6baf30'),
  headphones: u('1505740420928-5e560c06d30e'),
  sneaker: u('1542291026-7eec264c27ff'),
  sunglasses: u('1572635196237-14b3f281503f'),
  stool: u('1503602642458-232111445657'),
  store: u('1441986300917-64674bd600d8'),
  // Portraits
  womanA: u('1438761681033-6461ffad8d80'),
  womanB: u('1494790108377-be9c29b29330'),
  womanC: u('1534528741775-53994a69daeb'),
  womanD: u('1544005313-94ddf0286df2'),
  manA: u('1472099645785-5658abf4ff4e'),
  manB: u('1500648767791-00dcc994a43e'),
  manC: u('1506794778202-cad84cf45f1d'),
  manD: u('1507003211169-0a1dd7228f2d'),
  manSuit: u('1556157382-97eda2d62296'),
} as const
