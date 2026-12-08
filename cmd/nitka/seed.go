package main

import (
	"context"
	"errors"
	"fmt"

	"nitka/internal/core"
)

type seedDomain struct {
	name, icon, color string
	pages             []seedPage
}

// seedPage is created with its text; deps refer to other seed pages by key.
// A page without body stays a stub.
type seedPage struct {
	key, title, icon, summary string
	answers, deps             []string
	body                      string
}

var seedDomains = []seedDomain{
	{"Инфраструктура", "ph:hard-drives", "blue", []seedPage{
		{key: "servers", title: "Адреса серверов", icon: "ph:map-trifold",
			summary: "Список рабочих серверов с адресами и назначением, доступ только через VPN.",
			answers: []string{"Где находится сервер базы данных?", "Какой адрес у стейджинга?", "Где лежат резервные копии?"},
			body: `Все серверы живут в одном облаке, доступ только через VPN.

| Сервер | Адрес | Зачем |
| --- | --- | --- |
| app-1 | 10.0.1.10 | Основное приложение |
| db-1 | 10.0.1.20 | PostgreSQL |
| stage | 10.0.2.10 | Стейджинг для проверки релизов |
`},
		{key: "vpn", title: "Как подключиться к VPN", icon: "ph:lock-key", deps: []string{"servers"},
			summary: "Пошаговая настройка WireGuard для доступа к внутренним серверам.",
			answers: []string{"Как подключиться к VPN?", "Где взять конфигурацию WireGuard?", "Что делать, если VPN не подключается?"},
			body: `1. Попросите у администратора файл конфигурации.
2. Установите WireGuard и импортируйте файл.
3. Включите туннель и откройте адрес стейджинга из списка серверов.

Если не подключается, проверьте, что часы на компьютере идут верно.
`},
		{key: "monitoring", title: "Мониторинг и алерты", icon: "ph:chart-line", deps: []string{"servers"},
			summary: "Где смотреть графики серверов и как устроено дежурство по алертам.",
			answers: []string{"Где посмотреть графики нагрузки?", "Кому приходят алерты?", "Как меняется дежурный?"},
			body: `Графики по всем серверам — в Grafana, ссылка в закладках канала #infra.

Алерты приходят дежурному в Telegram. Дежурный меняется каждый понедельник.
`},
		{key: "deploy", title: "Деплой в прод", icon: "ph:cloud-arrow-up", deps: []string{"vpn", "monitoring"},
			summary: "Как выкатить новую версию в прод и как откатиться, если что-то пошло не так.",
			answers: []string{"Как задеплоить в прод?", "Как откатить неудачный релиз?", "Сколько смотреть на графики после деплоя?"},
			body: `Деплой запускается кнопкой в CI после зелёной сборки.

После деплоя 15 минут смотрим на графики ошибок. Если ошибок стало больше, откатываем
предыдущую версию той же кнопкой.
`},
		{key: "backups", title: "Резервные копии"},
	}},
	{"Бухгалтерия", "ph:calculator", "green", []seedPage{
		{key: "vacation", title: "Отпуск и отгулы", icon: "ph:calendar-dots",
			summary: "Сколько дней отпуска положено и как оформить отпуск или отгул.",
			answers: []string{"Сколько дней отпуска в году?", "За сколько дней подавать заявление?", "Как взять отгул?"},
			body: `В году 28 календарных дней отпуска. Заявление подаём за две недели через бухгалтерию.

Отгул на один день согласуем с руководителем, бухгалтерию просто ставим в копию.
`},
		{key: "trips", title: "Как оформить командировку за границу и вернуть деньги за билеты", icon: "ph:airplane-tilt",
			summary: "Что сделать до и после зарубежной командировки, чтобы вернуть деньги за билеты.",
			answers: []string{"Как оформить командировку?", "Какие документы сдать после поездки?", "В какой срок сдать отчёт?"},
			body: `До поездки: приказ от руководителя и бронь через бухгалтерию.

После поездки за пять рабочих дней сдаём посадочные, чеки и отчёт.
`},
		{key: "expenses", title: "Возврат расходов", icon: "ph:receipt", deps: []string{"trips"},
			summary: "Как вернуть деньги, потраченные на работу: чеки, сроки, выплата.",
			answers: []string{"Как вернуть деньги за покупку для работы?", "Когда придут деньги за расходы?"},
			body: `Чеки фотографируем и отправляем в бухгалтерию одним письмом за месяц.
Деньги приходят вместе с ближайшей зарплатой.
`},
		{key: "payroll", title: "Зарплатный календарь"},
	}},
	{"Команда", "ph:users-three", "orange", []seedPage{
		{key: "onboarding", title: "Первый день нового сотрудника", icon: "ph:handshake", deps: []string{"vpn", "vacation"},
			summary: "Чек-лист первого дня: техника, доступы, VPN, знакомство с командой.",
			answers: []string{"Что делать в первый рабочий день?", "Какие доступы нужны новичку?"},
			body: `- Получить ноутбук и доступы.
- Подключиться к VPN.
- Познакомиться с командой на утреннем созвоне.
- Прочитать, как устроены отпуска.
`},
		{key: "owners", title: "Кто за что отвечает", icon: "ph:identification-card",
			summary: "Кто отвечает за серверы, бухгалтерию и найм.",
			answers: []string{"К кому идти с вопросом про серверы?", "Кто отвечает за найм?", "Кто ведёт бухгалтерию?"},
			body: `| Область | Ответственный |
| --- | --- |
| Серверы | Олег |
| Бухгалтерия | Марина |
| Найм | Аня |
`},
		{key: "calls", title: "Правила созвонов", icon: "ph:video-camera"},
	}},
	{"Продукт", "ph:rocket-launch", "purple", []seedPage{
		{key: "releases", title: "Как мы планируем релизы", icon: "ph:calendar-dots", deps: []string{"deploy"},
			summary: "Ритм релизов: раз в две недели по средам, заморозка задач во вторник.",
			answers: []string{"Как часто выходят релизы?", "Когда замораживается список задач?"},
			body: `Релиз раз в две недели, по средам. Во вторник замораживаем список задач,
в среду утром выкатываем по инструкции деплоя.
`},
		{key: "glossary", title: "Глоссарий", icon: "ph:book-open",
			summary: "Короткие определения терминов, которые мы используем в работе.",
			answers: []string{"Что такое стейджинг?", "Что такое фича-флаг?"},
			body: `**Стейджинг** — копия прода для проверки.

**Фича-флаг** — переключатель, который прячет недоделанную функцию.
`},
		{key: "task", title: "Шаблон описания задачи", icon: "ph:clipboard-text", deps: []string{"glossary"},
			summary: "Шаблон описания задачи: проблема пользователя, результат, способ проверки.",
			answers: []string{"Как правильно описать задачу?", "Что должно быть в описании задачи?"},
			body: `Что болит у пользователя, что считаем результатом, как проверить.
`},
		{key: "feedback", title: "Обратная связь от клиентов", icon: "ph:chat-circle-dots"},
	}},
}

// seed fills an empty space with sample domains and pages, then edits one
// page so that its dependents become possibly outdated.
func seed(ctx context.Context, s *core.Space, user string) error {
	pages, err := s.List(ctx, false)
	if err != nil {
		return err
	}
	if len(pages) > 0 {
		return errors.New("seed: the space already has pages")
	}
	ids := map[string]string{}
	for _, d := range seedDomains {
		if err := s.SetDomain(ctx, user, d.name, core.DomainStyle{Icon: d.icon, Color: d.color}); err != nil {
			return err
		}
		for _, p := range d.pages {
			id, err := s.Create(ctx, user, core.NewPage{Title: p.title, Domain: d.name})
			if err != nil {
				return err
			}
			ids[p.key] = id
			e, commit, err := s.Source(ctx, id)
			if err != nil {
				return err
			}
			e.Icon, e.Summary, e.Answers, e.Body = p.icon, p.summary, p.answers, p.body
			for _, k := range p.deps {
				e.DependsOn = append(e.DependsOn, ids[k])
			}
			if _, err := s.SaveEdit(ctx, user, id, commit, e); err != nil {
				return fmt.Errorf("seed %q: %w", p.title, err)
			}
		}
	}
	e, commit, err := s.Source(ctx, ids["servers"])
	if err != nil {
		return err
	}
	e.Body += "| backup-1 | 10.0.1.30 | Резервные копии |\n"
	_, err = s.SaveEdit(ctx, user, ids["servers"], commit, e)
	return err
}
