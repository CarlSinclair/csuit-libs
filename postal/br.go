package postal

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

func (r *Resolver) getJSON(ctx context.Context, target string, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", r.UserAgent)
	resp, err := r.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return resp.StatusCode, fmt.Errorf("decode: %w", err)
	}
	return resp.StatusCode, nil
}

func (r *Resolver) lookupBR(ctx context.Context, cep string) ([]Place, error) {
	var via struct {
		Erro       any    `json:"erro"`
		Logradouro string `json:"logradouro"`
		Bairro     string `json:"bairro"`
		Localidade string `json:"localidade"`
		UF         string `json:"uf"`
		Estado     string `json:"estado"`
		IBGE       string `json:"ibge"`
	}
	status, viaErr := r.getJSON(ctx, "https://viacep.com.br/ws/"+cep+"/json/", &via)
	viaOK := viaErr == nil && status >= 200 && status < 300
	viaNotFound := viaErr == nil && status == http.StatusBadRequest
	if viaOK {
		erro := fmt.Sprint(via.Erro)
		if via.Erro != nil && (erro == "true" || erro == "1") {
			viaNotFound = true
		} else if via.Localidade != "" {
			return []Place{{Country: "BR", Postal: cep, Street: via.Logradouro, District: via.Bairro, City: via.Localidade, Region: via.Estado, RegionCode: via.UF, CityCode: via.IBGE, Source: "viacep"}}, nil
		}
	}

	var brasil struct {
		State        string `json:"state"`
		City         string `json:"city"`
		Neighborhood string `json:"neighborhood"`
		Street       string `json:"street"`
	}
	status2, baErr := r.getJSON(ctx, "https://brasilapi.com.br/api/cep/v1/"+cep, &brasil)
	if baErr == nil && status2 >= 200 && status2 < 300 && brasil.City != "" {
		uf := strings.ToUpper(brasil.State)
		return []Place{{Country: "BR", Postal: cep, Street: brasil.Street, District: brasil.Neighborhood, City: brasil.City, RegionCode: uf, CityCode: r.cityCodeBR(ctx, uf, brasil.City), Source: "brasilapi"}}, nil
	}
	baNotFound := baErr == nil && status2 == http.StatusNotFound
	if viaNotFound || baNotFound {
		return nil, ErrNotFound
	}
	return nil, fmt.Errorf("%w: viacep status=%d err=%v; brasilapi status=%d err=%v", ErrUpstream, status, viaErr, status2, baErr)
}

// cityCodeBR finds the IBGE code of a town, "" when the list is unavailable or
// has no such town. brasilapi's postal code answer does not carry the code.
func (r *Resolver) cityCodeBR(ctx context.Context, uf, city string) string {
	var towns []struct {
		Name string `json:"nome"`
		Code string `json:"codigo_ibge"`
	}
	if _, err := r.getJSON(ctx, "https://brasilapi.com.br/api/ibge/municipios/v1/"+url.PathEscape(uf), &towns); err != nil {
		return ""
	}
	want := plainName(city)
	for _, t := range towns {
		if plainName(t.Name) == want {
			return t.Code
		}
	}
	return ""
}

var plainLetters = strings.NewReplacer("Á", "A", "À", "A", "Â", "A", "Ã", "A", "É", "E", "Ê", "E", "Í", "I", "Ó", "O", "Ô", "O", "Õ", "O", "Ú", "U", "Ü", "U", "Ç", "C", "-", " ", "'", " ")

// plainName upper-cases a town name and drops accents and punctuation.
func plainName(s string) string {
	return strings.Join(strings.Fields(plainLetters.Replace(strings.ToUpper(s))), " ")
}
