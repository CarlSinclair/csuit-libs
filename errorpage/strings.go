package errorpage

import "net/http"

var catalog = map[string]map[string]string{
	"en": {"page_not_found": "Page not found", "page_not_found_body": "The page you are looking for does not exist or has moved.", "forbidden_error": "Access denied", "forbidden_error_body": "You do not have permission to view this page.", "bad_request_error": "Invalid request", "bad_request_error_body": "The request could not be understood. Go back and try again.", "client_error": "Request not completed", "client_error_body": "The request could not be completed. Go back and try again.", "server_error": "Something went wrong", "server_error_body": "An error occurred on our side. Please try again in a moment.", "error_home": "Back to start"},
	"es": {"page_not_found": "Página no encontrada", "page_not_found_body": "La página que buscas no existe o se ha movido.", "forbidden_error": "Acceso denegado", "forbidden_error_body": "No tienes permiso para ver esta página.", "bad_request_error": "Solicitud no válida", "bad_request_error_body": "No se pudo entender la solicitud. Vuelve atrás e inténtalo de nuevo.", "client_error": "Solicitud no completada", "client_error_body": "No se pudo completar la solicitud. Vuelve atrás e inténtalo de nuevo.", "server_error": "Algo salió mal", "server_error_body": "Se produjo un error de nuestro lado. Inténtalo de nuevo en un momento.", "error_home": "Volver al inicio"},
	"pt": {"page_not_found": "Página não encontrada", "page_not_found_body": "A página que você procura não existe ou foi movida.", "forbidden_error": "Acesso negado", "forbidden_error_body": "Você não tem permissão para ver esta página.", "bad_request_error": "Solicitação inválida", "bad_request_error_body": "Não foi possível entender a solicitação. Volte e tente novamente.", "client_error": "Solicitação não concluída", "client_error_body": "Não foi possível concluir a solicitação. Volte e tente novamente.", "server_error": "Algo deu errado", "server_error_body": "Ocorreu um erro do nosso lado. Tente novamente em instantes.", "error_home": "Voltar ao início"},
	"fr": {"page_not_found": "Page introuvable", "page_not_found_body": "La page que vous cherchez n'existe pas ou a été déplacée.", "forbidden_error": "Accès refusé", "forbidden_error_body": "Vous n'avez pas l'autorisation de voir cette page.", "bad_request_error": "Requête invalide", "bad_request_error_body": "La requête n'a pas pu être comprise. Revenez en arrière et réessayez.", "client_error": "Requête non aboutie", "client_error_body": "La requête n'a pas pu aboutir. Revenez en arrière et réessayez.", "server_error": "Une erreur s'est produite", "server_error_body": "Une erreur est survenue de notre côté. Réessayez dans un instant.", "error_home": "Retour à l'accueil"},
	"it": {"page_not_found": "Pagina non trovata", "page_not_found_body": "La pagina che cerchi non esiste o è stata spostata.", "forbidden_error": "Accesso negato", "forbidden_error_body": "Non hai il permesso di vedere questa pagina.", "bad_request_error": "Richiesta non valida", "bad_request_error_body": "Non è stato possibile comprendere la richiesta. Torna indietro e riprova.", "client_error": "Richiesta non completata", "client_error_body": "Non è stato possibile completare la richiesta. Torna indietro e riprova.", "server_error": "Qualcosa è andato storto", "server_error_body": "Si è verificato un errore da parte nostra. Riprova tra un momento.", "error_home": "Torna all'inizio"},
	"ru": {"page_not_found": "Страница не найдена", "page_not_found_body": "Страница, которую вы ищете, не существует или была перемещена.", "forbidden_error": "Доступ запрещён", "forbidden_error_body": "У вас нет прав для просмотра этой страницы.", "bad_request_error": "Некорректный запрос", "bad_request_error_body": "Не удалось понять запрос. Вернитесь назад и попробуйте снова.", "client_error": "Запрос не выполнен", "client_error_body": "Не удалось выполнить запрос. Вернитесь назад и попробуйте снова.", "server_error": "Что-то пошло не так", "server_error_body": "На нашей стороне произошла ошибка. Повторите попытку через минуту.", "error_home": "На главную"},
	"ar": {"page_not_found": "الصفحة غير موجودة", "page_not_found_body": "الصفحة التي تبحث عنها غير موجودة أو تم نقلها.", "forbidden_error": "تم رفض الوصول", "forbidden_error_body": "ليس لديك إذن لعرض هذه الصفحة.", "bad_request_error": "طلب غير صالح", "bad_request_error_body": "تعذر فهم الطلب. عد وحاول مرة أخرى.", "client_error": "لم يكتمل الطلب", "client_error_body": "تعذر إكمال الطلب. عد وحاول مرة أخرى.", "server_error": "حدث خطأ ما", "server_error_body": "حدث خطأ من جانبنا. يرجى المحاولة مرة أخرى بعد قليل.", "error_home": "العودة إلى البداية"},
	"ja": {"page_not_found": "ページが見つかりません", "page_not_found_body": "お探しのページは存在しないか、移動されました。", "forbidden_error": "アクセスが拒否されました", "forbidden_error_body": "このページを表示する権限がありません。", "bad_request_error": "無効なリクエスト", "bad_request_error_body": "リクエストを理解できませんでした。戻ってもう一度お試しください。", "client_error": "リクエストを完了できませんでした", "client_error_body": "リクエストを完了できませんでした。戻ってもう一度お試しください。", "server_error": "問題が発生しました", "server_error_body": "サーバー側でエラーが発生しました。しばらくしてからもう一度お試しください。", "error_home": "最初に戻る"},
	"ko": {"page_not_found": "페이지를 찾을 수 없습니다", "page_not_found_body": "찾으시는 페이지가 없거나 이동되었습니다.", "forbidden_error": "접근이 거부되었습니다", "forbidden_error_body": "이 페이지를 볼 권한이 없습니다.", "bad_request_error": "잘못된 요청", "bad_request_error_body": "요청을 이해할 수 없습니다. 돌아가서 다시 시도하세요.", "client_error": "요청을 완료하지 못했습니다", "client_error_body": "요청을 완료할 수 없습니다. 돌아가서 다시 시도하세요.", "server_error": "문제가 발생했습니다", "server_error_body": "서버 쪽에서 오류가 발생했습니다. 잠시 후 다시 시도하세요.", "error_home": "처음으로 돌아가기"},
	"zh": {"page_not_found": "页面未找到", "page_not_found_body": "您要查找的页面不存在或已被移动。", "forbidden_error": "访问被拒绝", "forbidden_error_body": "您无权查看此页面。", "bad_request_error": "请求无效", "bad_request_error_body": "无法理解该请求。请返回后重试。", "client_error": "请求未完成", "client_error_body": "无法完成该请求。请返回后重试。", "server_error": "出了点问题", "server_error_body": "我们这边发生了错误。请稍后重试。", "error_home": "返回首页"},
}

func Strings(lang string) map[string]string {
	if m, ok := catalog[lang]; ok {
		return m
	}
	return catalog["en"]
}

type headerSent struct{ http.ResponseWriter }

func (headerSent) WriteHeader(int) {}

func HeaderSent(w http.ResponseWriter) http.ResponseWriter { return headerSent{w} }

func ErrKey(code int) string {
	switch {
	case code == http.StatusNotFound:
		return "err.not_found"
	case code >= 400 && code < 500:
		return "err.bad_request"
	default:
		return "err.generic"
	}
}
