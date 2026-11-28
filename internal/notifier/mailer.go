// Package notifier — консьюмер событий из RabbitMQ: разбирает сообщения
// из очереди email-уведомлений и отправляет письма по SMTP.
package notifier

import (
	"mime"
	"net/smtp"
)

// Mailer отправляет письма по SMTP.
type Mailer struct {
	host string
	port string
	from string
}

// NewMailer создаёт Mailer с настройками из конфига.
func NewMailer(host, port, from string) *Mailer {
	return &Mailer{host: host, port: port, from: from}
}

// Addr возвращает адрес SMTP-сервера строкой «host:port» — удобно для логов.
func (m *Mailer) Addr() string {
	return m.host + ":" + m.port
}

// Send отправляет письмо. MailPit работает без аутентификации, поэтому auth=nil;
// в проде заменим на AWS SES — интерфейс Mailer не изменится, поменяется только реализация.
func (m *Mailer) Send(to, subject, body string) error {
	addr := m.host + ":" + m.port

	// Заголовки отделяются от тела письма пустой строкой; строки — через CRLF по стандарту SMTP.
	//
	// Без MIME-заголовков почтовый сервер не знает, в какой кодировке тело:
	// кириллица (UTF-8 байты) будет прочитана как Latin-1 и превратится в
	// «Ð—Ð°ÐºÐ°Ð·» вместо «Заказ».
	msg := "From: " + m.from + "\r\n" +
		"To: " + to + "\r\n" +
		// RFC: заголовки должны быть ASCII, поэтому кириллицу в теме
		// кодируем по RFC 2047 (=?UTF-8?Q?...?=).
		"Subject: " + mime.QEncoding.Encode("UTF-8", subject) + "\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=UTF-8\r\n" +
		"Content-Transfer-Encoding: 8bit\r\n" +
		"\r\n" +
		body

	return smtp.SendMail(addr, nil, m.from, []string{to}, []byte(msg))
}
