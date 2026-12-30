package clientbank

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/text/encoding/charmap"
)

func TestStatementWindows(t *testing.T) {
	const header = `1CClientBankExchange
ВерсияФормата=1.03
Кодировка=Windows
РасчСчет=40702810000000000001
СекцияРасчСчет
РасчСчет=40702810000000000001
КонецРасчСчет
`
	const doc = `СекцияДокумент=Платежное поручение
Номер=001
Дата=20.10.2025
ДатаПоступило=21.10.2025
ПлательщикСчет=40702810000000000002
ПлательщикИНН=7710140679
ПолучательИНН=7708806062
ПолучательСчет=40702810000000000001
Сумма=12.34
НазначениеПлатежа=Оплата INV:СО-001 SBP:42
КонецДокумента
`
	const end = "КонецФайла"
	encode := func(s string) string {
		b, err := charmap.Windows1251.NewEncoder().String(strings.ReplaceAll(s, "\n", "\r\n"))
		require.NoError(t, err)
		return base64.StdEncoding.EncodeToString([]byte(b))
	}
	a, err := Parse(encode(header+doc+strings.Replace(doc, "Номер=001", "Номер=2", 1)+end), time.UTC)
	require.NoError(t, err)
	require.Len(t, a, 2)
	require.Equal(t, "СО-001", a[0].Invoice)
	require.Equal(t, "42", a[0].Payment)
	require.NotEqual(t, a[0].Key, a[1].Key)
	for _, bad := range []string{
		header + doc + strings.Replace(doc, "12.34", "12.35", 1) + end,
		header + doc + doc + doc, header + strings.Replace(doc, "SBP:42", "SBP:42 SBP:43", 1) + end,
		header + strings.Replace(doc, "INV:", "inv:", 1) + end,
		header + strings.Replace(doc, "12.34", "12.345", 1) + end,
		header + strings.Replace(doc, "ДатаПоступило", "ДатаСписано=21.10.2025\nДатаПоступило", 1) + end,
		strings.Replace(header, "40702810000000000001", "40702810000000000002", 1) + doc + end,
		strings.Replace(header, "1.03", "1.02", 1) + doc + end,
	} {
		_, err = Parse(encode(bad), time.UTC)
		require.Error(t, err)
	}
}
