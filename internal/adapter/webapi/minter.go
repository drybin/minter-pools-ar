package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/MinterTeam/minter-go-sdk/v2/api/http_client"
	"github.com/MinterTeam/minter-go-sdk/v2/api/http_client/models"
	"github.com/MinterTeam/minter-go-sdk/v2/transaction"
	"github.com/MinterTeam/minter-go-sdk/v2/wallet"
	"github.com/drybin/minter-pools-ar/internal/domain/helpers"
	"github.com/drybin/minter-pools-ar/internal/domain/model"
	"github.com/drybin/minter-pools-ar/pkg/wrap"
)

type MinterWebapi struct {
	client      *http_client.Client
	clientGate  *http_client.Client
	gateURL     string
	explorerURL string
	passPhrase  string
}

func NewMinterWebapi(
	client *http_client.Client,
	clientGate *http_client.Client,
	gateURL string,
	explorerURL string,
	passPhrase string,
) *MinterWebapi {
	return &MinterWebapi{
		client:      client,
		clientGate:  clientGate,
		gateURL:     strings.TrimRight(gateURL, "/"),
		explorerURL: strings.TrimRight(explorerURL, "/"),
		passPhrase:  passPhrase,
	}
}

type gateNonceResponse struct {
	Nonce json.RawMessage `json:"nonce"`
}

type explorerAddressesResponse struct {
	Data struct {
		Balances []struct {
			Coin struct {
				Symbol string `json:"symbol"`
			} `json:"coin"`
			BIPAmount string `json:"bip_amount"`
		} `json:"balances"`
	} `json:"data"`
}

func bipStringToPipCeil(value string) (*big.Int, error) {
	rat, ok := new(big.Rat).SetString(strings.TrimSpace(value))
	if !ok {
		return nil, wrap.Errorf("invalid BIP amount %q", value)
	}

	scale := big.NewInt(1_000_000_000_000_000_000)
	numerator := new(big.Int).Mul(rat.Num(), scale)
	quotient, remainder := new(big.Int).QuoRem(numerator, rat.Denom(), new(big.Int))
	if remainder.Sign() > 0 {
		quotient.Add(quotient, big.NewInt(1))
	}

	return quotient, nil
}

func (c *MinterWebapi) getGateNonce(ctx context.Context, address string) (uint64, error) {
	requestURL := c.gateURL + "/nonce/" + url.PathEscape(address)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return 0, wrap.Errorf("failed to create Gate nonce request: %w", err)
	}

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, wrap.Errorf("failed to get nonce from Gate: %w", err)
	}
	defer func() {
		_ = response.Body.Close()
	}()

	body, err := io.ReadAll(response.Body)
	if err != nil {
		return 0, wrap.Errorf("failed to read Gate nonce response: %w", err)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return 0, wrap.Errorf("Gate nonce request failed with status %d: %s", response.StatusCode, strings.TrimSpace(string(body)))
	}

	var nonceResponse gateNonceResponse
	if err := json.Unmarshal(body, &nonceResponse); err != nil {
		return 0, wrap.Errorf("failed to decode Gate nonce response: %w", err)
	}

	nonceValue := strings.Trim(strings.TrimSpace(string(nonceResponse.Nonce)), `"`)
	nonce, err := strconv.ParseUint(nonceValue, 10, 64)
	if err != nil {
		return 0, wrap.Errorf("failed to parse Gate nonce %q: %w", nonceValue, err)
	}

	return nonce, nil
}

func (c *MinterWebapi) GetBalance(ctx context.Context, address string) (*float64, error) {
	requestURL := c.explorerURL + "/addresses/" + url.PathEscape(address)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return nil, wrap.Errorf("failed to create Explorer balance request: %w", err)
	}

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, wrap.Errorf("failed to get balance from Explorer: %w", err)
	}
	defer func() {
		_ = response.Body.Close()
	}()

	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, wrap.Errorf("failed to read Explorer balance response: %w", err)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, wrap.Errorf("Explorer balance request failed with status %d: %s", response.StatusCode, strings.TrimSpace(string(body)))
	}

	var balanceResponse explorerAddressesResponse
	if err := json.Unmarshal(body, &balanceResponse); err != nil {
		return nil, wrap.Errorf("failed to decode Explorer balance response: %w", err)
	}

	for _, balance := range balanceResponse.Data.Balances {
		if balance.Coin.Symbol != "BIP" {
			continue
		}

		bipAmount, err := strconv.ParseFloat(strings.TrimSpace(balance.BIPAmount), 64)
		if err != nil {
			return nil, wrap.Errorf("failed to convert Explorer BIP balance: %w", err)
		}
		return &bipAmount, nil
	}

	return nil, wrap.Errorf("BIP balance not found in Explorer response")
}

func (c *MinterWebapi) GetSwapPoolInfo(ctx context.Context, pair model.ChainikCoin) (
	*model.SwapPoolInfo,
	error,
) {
	res, err := c.client.SwapPool(uint64(pair.Coin0Id), uint64(pair.Coin1Id), 0)
	if err != nil {
		return nil, wrap.Errorf("failed to get swap pool info: %w", err)
	}

	amount0, err := helpers.BipFromApiToFloat(res.Amount0)
	if err != nil {
		return nil, wrap.Errorf("failed to convert amount0 to float: %w", err)
	}

	amount1, err := helpers.BipFromApiToFloat(res.Amount1)
	if err != nil {
		return nil, wrap.Errorf("failed to convert amount1 to float: %w", err)
	}

	liquidity, err := helpers.BipFromApiToFloat(res.Liquidity)
	if err != nil {
		return nil, wrap.Errorf("failed to convert liquidity to float: %w", err)
	}

	price, err := strconv.ParseFloat(res.Price, 64)
	if err != nil {
		return nil, wrap.Errorf("failed to parse price as float: %w", err)
	}

	return &model.SwapPoolInfo{
		Amount0:   *amount0,
		Amount1:   *amount1,
		ID:        res.ID,
		Liquidity: *liquidity,
		Price:     price,
	}, nil
}

func (c *MinterWebapi) Buy(ctx context.Context, path model.Path) error {
	w, _ := wallet.Create(c.passPhrase, "")
	nonce, _ := c.client.Nonce(w.Address)

	amountToSpend := transaction.BipToPip(transaction.BipToPip(big.NewInt(int64(path.MinCoinAmount + 1.0))))
	minReceive := transaction.BipToPip(transaction.BipToPip(big.NewInt(int64(path.MinCoinAmount + 20.0))))

	data := transaction.NewBuySwapPoolData().SetValueToBuy(minReceive).SetMaximumValueToSell(amountToSpend)
	for _, coinId := range path.CoinIds {
		data.AddCoin(uint64(coinId))
	}

	// Формируем BuySwapPool транзакцию через несколько пулов
	tx, err := transaction.NewBuilder(transaction.MainNetChainID).NewTransaction(data)

	if err != nil {
		log.Fatalf("Ошибка создания транзакции: %v", err)
	}

	sign, _ := tx.SetNonce(nonce).SetGasPrice(220).SetGasCoin(0).Sign(w.PrivateKey)
	encode, _ := sign.Encode()
	//fmt.Printf("encode: %v\n", encode)
	hash, _ := sign.Hash()
	fmt.Printf("hash: %v\n", hash)

	//res, err := c.client.WithDebug(true).SendTransaction(encode)
	res, err := c.client.SendTransaction(encode)
	if err != nil {
		_, m, _ := c.client.ErrorBody(err)

		if m.Error.Code != "703" {
			os.Exit(1)
		}
		fmt.Println("Error 703")
		return err
	}
	if res.Code != 0 {
		panic(res.Log)
	}
	fmt.Printf("sendData: %v\n", res)
	return nil

	//time.Sleep(5 * time.Second)
	//response, err := c.client.Transaction(hash)
	//if err != nil {
	//	log.Fatalf("Ошибка создания транзакции: %w", err)
	//}
	//fmt.Printf("response: %v\n", response)
	//_, _ = c.client.Marshal(response)
	//sendData := new(models.SendData)
	//_ = response.Data.UnmarshalTo(sendData)
	//_, _ = c.client.Marshal(sendData)
	//fmt.Printf("sendData: %v\n", sendData)
	//os.Exit(1)
	//return nil
}

func (c *MinterWebapi) BuyRaw(ctx context.Context, swapData model.SwapData) (*model.BuyRawResponse, error) {
	w, _ := wallet.Create(c.passPhrase, "")
	nonce, _ := c.client.Nonce(w.Address)

	amountInFloat, err := strconv.ParseFloat(strings.TrimSpace(swapData.AmountIn), 64)
	if err != nil {
		log.Fatalf("failed to convert amountIn to float: %v", err)
	}

	amountIn := int64(math.Ceil(amountInFloat))

	amountOutFloat, err := strconv.ParseFloat(strings.TrimSpace(swapData.AmountOut), 64)
	if err != nil {
		log.Fatalf("failed to convert amountIn to float: %v", err)
	}

	amountOut := int64(math.Ceil(amountOutFloat))

	fmt.Printf("amountIn: %v\n", amountInFloat)
	fmt.Printf("amountIn: %v\n", amountIn)

	fmt.Printf("amountOut: %v\n", amountOutFloat)
	fmt.Printf("amountOut: %v\n", amountOut)

	amountInMinter := transaction.BipToPip(big.NewInt(amountIn))
	amountOutMinter := transaction.BipToPip(big.NewInt(amountOut))

	data := transaction.NewBuySwapPoolData().SetValueToBuy(amountOutMinter).SetMaximumValueToSell(amountInMinter)
	for _, coin := range swapData.Coins {
		data.AddCoin(uint64(coin.ID))
	}

	// Формируем BuySwapPool транзакцию через несколько пулов
	tx, err := transaction.NewBuilder(transaction.MainNetChainID).NewTransaction(data)

	if err != nil {
		return nil, wrap.Errorf("Ошибка создания транзакции: %w", err)
	}

	sign, _ := tx.SetNonce(nonce).SetGasPrice(1).SetGasCoin(0).Sign(w.PrivateKey)
	encode, _ := sign.Encode()
	//fmt.Printf("encode: %v\n", encode)
	hash, _ := sign.Hash()
	fmt.Printf("hash: %v\n", hash)

	res, err := c.clientGate.WithDebug(true).SendTransaction(encode)
	//res, err := c.client.SendTransaction(encode)
	if err != nil {
		respCode, m, errBody := c.clientGate.ErrorBody(err)
		if respCode == 0 {
			fmt.Println("TRANSACTION WARNING")
		} else {

			fmt.Println("TRANSACTION ERROR")

			fmt.Printf("error=%v\n", err)
			fmt.Printf("errorBody=%v\n", errBody)

			fmt.Printf("respCode=%v\n", respCode)
			if res != nil {
				fmt.Printf("res=%v\n", res)
			}

			if m != nil {
				fmt.Printf("m=%v\n", m)
				fmt.Printf("errorCode=%v\n", m.Error.Code)
			}

			return nil, wrap.Errorf("Ошибка проведения транзакции: %w", err)
		}
	}

	if res != nil && res.Code != 0 {
		return nil, wrap.Errorf("Код транзакции: %d", res.Code)
	}

	balance, err := c.GetBalance(ctx, w.Address)
	if err != nil {
		return nil, wrap.Errorf("failed to get balance: %w", err)
	}

	result := model.BuyRawResponse{
		AmountIn:        amountIn,
		AmountOut:       amountOut,
		TransactionHash: hash,
		Balance:         *balance,
	}

	return &result, nil
}

func (c *MinterWebapi) BuyRawFloat(ctx context.Context, swapData model.SwapData) (*model.BuyRawResponse, error) {
	fmt.Println("TRANSACTION ATTEMPT")
	w, _ := wallet.Create(c.passPhrase, "")
	nonce, err := c.getGateNonce(ctx, w.Address)
	if err != nil {
		return nil, err
	}
	// Gate returns the last used nonce; a new transaction needs the next one.
	fmt.Printf("Gate nonce: last=%d next=%d\n", nonce, nonce+1)
	nonce++

	fmt.Printf("swapData: %v\n", swapData)
	amountInFloat, err := strconv.ParseFloat(strings.TrimSpace(swapData.AmountIn), 64)
	if err != nil {
		log.Fatalf("failed to convert amountIn to float: %v", err)
	}

	amountOutFloat, err := strconv.ParseFloat(strings.TrimSpace(swapData.AmountOut), 64)
	if err != nil {
		log.Fatalf("failed to convert amountIn to float: %v", err)
	}

	amountInMinter, err := bipStringToPipCeil(swapData.AmountIn)
	if err != nil {
		return nil, err
	}
	amountOutMinter := transaction.FloatBipToPip(amountOutFloat)

	data := transaction.NewBuySwapPoolData().SetValueToBuy(amountOutMinter).SetMaximumValueToSell(amountInMinter)
	for _, coin := range swapData.Coins {
		data.AddCoin(uint64(coin.ID))
	}

	tx, err := transaction.NewBuilder(transaction.MainNetChainID).NewTransaction(data)

	if err != nil {
		return nil, wrap.Errorf("Failed to create transaction: %w", err)
	}

	sign, _ := tx.SetNonce(nonce).SetGasCoin(uint64(swapData.Coins[0].ID)).Sign(w.PrivateKey)
	encode, _ := sign.Encode()
	hash, _ := sign.Hash()

	res, err := c.clientGate.WithDebug(true).SendTransaction(encode)
	if err != nil {
		respCode, m, errBody := c.clientGate.ErrorBody(err)

		if respCode == 0 {
			// Gate accepted the transaction, but the SDK failed to decode its
			// response because Gate returns numeric fields where the SDK expects strings.
			fmt.Println("TRANSACTION WARNING")
		} else if m != nil {
			fmt.Println("TRANSACTION ERROR")
			fmt.Printf("error=%v\n", err)
			fmt.Printf("m=%v\n", m)
			fmt.Printf("errorBody=%v\n", errBody)
			needVal := c.tryToParseAmountError(m)
			if needVal != nil {
				fmt.Printf("needVal=%v\n", *needVal)
				result := model.BuyRawResponse{AmountInFloat: *needVal}
				return &result, wrap.Errorf("Failed to make transaction: %w", err)
			}

			return nil, wrap.Errorf("Failed to make transaction: %w", err)
		} else {
			fmt.Println("TRANSACTION ERROR")
			fmt.Printf("error=%v\n", err)
			fmt.Printf("errorBody=%v\n", errBody)

			fmt.Printf("respCode=%v\n", respCode)
			return nil, wrap.Errorf("Failed to make transaction: %w", err)
		}
	}

	if res != nil && res.Code != 0 {
		return nil, wrap.Errorf("Transaction code: %d", res.Code)
	}

	balanceValue := 0.0
	balance, err := c.GetBalance(ctx, w.Address)
	if err != nil {
		fmt.Printf("balance warning: %v\n", err)
	} else {
		balanceValue = *balance
	}

	result := model.BuyRawResponse{
		AmountInFloat:   amountInFloat,
		AmountOutFloat:  amountOutFloat,
		TransactionHash: hash,
		Balance:         balanceValue,
	}

	return &result, nil
}

func (c *MinterWebapi) tryToParseAmountError(m *models.ErrorBody) *float64 {
	val, ok := m.Error.Data["needed_spend_value"]

	if ok {
		spendVal, err := helpers.BipFromApiToFloat(val)
		if err != nil {
			return nil
		}

		return spendVal
	}

	return nil
}
