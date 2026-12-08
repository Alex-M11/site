package main

// ManualItem — пункт ручної перевірки (оцінює людина).
type ManualItem struct {
	Key    string `json:"key"`
	Module string `json:"module"`
	Title  string `json:"title"`
	Hint   string `json:"hint"`
}

var manualCatalog = []ManualItem{
	{"screen.pixels", "screen", "Биті або застряглі пікселі", "Уважно огляньте кожен колір, особливо білий і чорний."},
	{"screen.spots", "screen", "Плями та дефекти матриці", "Плями, смуги, «тиск» на матриці, подряпини."},
	{"screen.backlight", "screen", "Рівномірність підсвічування та засвіти", "На чорному фоні в темряві перевірте краї та кути."},

	{"periph.keyboard", "periph", "Клавіатура", "Усі клавіші натискаються й реєструються, немає залипань."},
	{"periph.touchpad", "periph", "Тачпад", "Рух курсора по всій площі, кліки, прокрутка двома пальцями."},
	{"periph.camera", "periph", "Вебкамера", "Є зображення, немає смуг і плям."},
	{"periph.mic", "periph", "Мікрофон", "Запис чути без сильних шумів і тріску."},
	{"periph.speakers", "periph", "Динаміки", "Обидва канали звучать, немає хрипу й деренчання."},
	{"periph.wifi", "periph", "Wi-Fi", "Адаптер бачить мережі; підключення — лише за згодою власника."},
	{"periph.bluetooth", "periph", "Bluetooth", "Адаптер присутній, знаходить пристрої поруч."},
	{"periph.usb", "periph", "USB-порти", "Кожен порт розпізнає тестовий USB-пристрій."},
	{"periph.video", "periph", "HDMI / USB-C (відеовихід)", "Зовнішній дисплей показує зображення."},
	{"periph.ethernet", "periph", "Ethernet (якщо є роз'єм)", "Під'єднайте мережевий кабель: з'єднання встановлюється, швидкість 1 Гбіт/с або вища."},
	{"periph.audiojack", "periph", "Роз'єм для навушників", "У навушниках чути обидва канали, немає тріску при похитуванні штекера."},
	{"periph.power", "periph", "Роз'єм живлення та заряджання", "Заряджання стабільне, живлення не зникає при легкому похитуванні штекера."},

	{"security.label", "security", "Серійний номер на наклейці збігається з програмним", "Порівняйте наклейку на дні корпусу з номером у програмі."},
	{"security.docs", "security", "Документ або чек із серійним номером", "Попросіть у продавця чек/гарантійний талон і звірте серійний номер."},

	{"case.body", "case", "Загальний стан корпусу, тріщини", "Огляньте кришку, дно, кути, рамку екрана."},
	{"case.hinges", "case", "Петлі та кріплення екрана", "Кришка тримає положення, немає люфту, скрипу, тріщин біля петель."},
	{"case.repair", "case", "Сліди ремонту або розбирання", "Зірвані гвинти, сліди інструменту, нерівні зазори, пломби."},
	{"case.liquid", "case", "Ознаки потрапляння рідини", "Липкі клавіші, плями, окиснення в роз'ємах."},
	{"case.screws", "case", "Стан гвинтів і роз'ємів", "Усі гвинти на місці, роз'єми не розхитані."},
	{"case.fans", "case", "Вентилятори під навантаженням", "Під час тесту CPU/GPU вентилятори розкручуються, немає скреготу, дзижчання чи клацання."},
	{"case.charger", "case", "Відповідність зарядного пристрою моделі", "Потужність і напруга на блоці живлення відповідають ноутбуку."},
}

func manualTitle(key string) string {
	for _, m := range manualCatalog {
		if m.Key == key {
			return m.Title
		}
	}
	return key
}

// Офіційні сторінки перевірки гарантії / серійного номера виробників.
var warrantyPages = []struct {
	Match string
	Name  string
	URL   string
}{
	{"lenovo", "Lenovo", "https://pcsupport.lenovo.com/us/en/warranty-lookup"},
	{"hewlett", "HP", "https://support.hp.com/checkwarranty"},
	{"hp", "HP", "https://support.hp.com/checkwarranty"},
	{"dell", "Dell", "https://www.dell.com/support/home/en-us?app=warranty"},
	{"alienware", "Dell", "https://www.dell.com/support/home/en-us?app=warranty"},
	{"asus", "ASUS", "https://www.asus.com/support/warranty-status-inquiry/"},
	{"acer", "Acer", "https://www.acer.com/us-en/support/warranty/warranty-review"},
	{"micro-star", "MSI", "https://www.msi.com/support/technical_details/product-warranty-related"},
	{"msi", "MSI", "https://www.msi.com/support/technical_details/product-warranty-related"},
	{"gigabyte", "GIGABYTE", "https://www.gigabyte.com/Support/Consumer/Warranty/Check"},
	{"huawei", "Huawei", "https://consumer.huawei.com/en/support/warranty-query/"},
	{"microsoft", "Microsoft Surface", "https://support.microsoft.com/en-us/surface/hardware-warranty/"},
}

// Перелік перевірок для розділу «Покриття перевірки» у звіті.
type CoverageItem struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Kind  string `json:"kind"` // auto | manual | test
}

var coverageCatalog = []CoverageItem{
	{"data.system", "Збір характеристик", "auto"},
	{"data.storage", "SSD / HDD (SMART)", "auto"},
	{"data.battery", "Акумулятор", "auto"},
	{"data.security", "Безпека й ідентифікація", "auto"},
	{"data.events", "Журнал збоїв Windows", "auto"},
	{"data.peripherals", "Наявність периферійних пристроїв", "auto"},
	{"data.winhealth", "Стан Windows і ПЗ", "auto"},
	{"data.network", "Мережеві адаптери", "auto"},
	{"test.cpu", "Тест стабільності CPU", "test"},
	{"test.gpu", "Тест GPU", "test"},
	{"test.ram", "Тест оперативної пам'яті", "test"},
	{"test.disk*", "Сканування поверхні диска", "test"},
	{"test.battery", "Тест розряду батареї", "test"},
	{"test.vram", "Тест відеопам'яті", "test"},
	{"test.refresh", "Частота оновлення екрана", "test"},
	{"test.screen", "Тест екрана (кольори)", "test"},
	{"test.keyboard", "Тест клавіатури", "test"},
	{"test.touchpad", "Тест тачпада", "test"},
}
