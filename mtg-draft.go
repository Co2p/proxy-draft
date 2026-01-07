package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/briandowns/spinner"
)

const NUM_PLAYERS = 2
const BOOSTERS_PER_PLAYER = 1
const SET_CODE = "blb"
const INCLUDE_TOKEN = true

// Card represents a Magic: The Gathering card
type Card struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	ImageURI   string `json:"image_uris"`
	ScryfallID string `json:"scryfall_id"`
}

// ScryfallCard represents the full Scryfall card response
type ScryfallCard struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	ImageURIs  map[string]string `json:"image_uris"`
	ScryfallID string            `json:"scryfall_id"`
	Rarity     string            `json:"rarity"`
	TypeLine   string            `json:"type_line"`
	OracleText string            `json:"oracle_text"`
	AllParts   []interface{}     `json:"all_parts"`
}

func downloadArt(card ScryfallCard, artFileName string, wg *sync.WaitGroup) (err error) {
	defer wg.Done()

	// Use the normal image if available, otherwise use the small image
	imageURL := card.ImageURIs["normal"]
	if imageURL == "" {
		imageURL = card.ImageURIs["small"]
	}

	if imageURL == "" {
		return fmt.Errorf("no image URL available for card %s", card.Name)
	}

	res, err := http.Get(imageURL)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	file, err := os.Create(artFileName)
	if err != nil {
		return err
	}
	defer file.Close()

	_, err = io.Copy(file, res.Body)
	if err != nil {
		return err
	}

	return nil
}

func getRandomCardsFromSet(setCode string, count int) ([]ScryfallCard, error) {
	// Use Scryfall API to get random cards from the set
	url := fmt.Sprintf("https://api.scryfall.com/cards/search?q=set:%s+game:paper&unique=prints", setCode)
	res, err := http.Get(url)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	// Parse the response to get card IDs
	var result map[string]interface{}
	if err := json.NewDecoder(res.Body).Decode(&result); err != nil {
		return nil, err
	}

	// Extract card data from the response
	cardsData, ok := result["data"].([]interface{})
	if !ok || len(cardsData) == 0 {
		return nil, fmt.Errorf("no cards found in set %s", setCode)
	}

	// For simplicity, just take the first 'count' cards
	// In a real implementation, you'd want to randomize this
	var cards []ScryfallCard
	for i := 0; i < count && i < len(cardsData); i++ {
		cardData := cardsData[i].(map[string]interface{})

		// Extract image URIs
		imageURIs := make(map[string]string)
		if uris, ok := cardData["image_uris"].(map[string]interface{}); ok {
			for k, v := range uris {
				if urlStr, ok := v.(string); ok {
					imageURIs[k] = urlStr
				}
			}
		}

		// Extract rarity
		rarity := "common"
		if r, ok := cardData["rarity"].(string); ok {
			rarity = r
		}

		// Extract type line
		typeLine := ""
		if t, ok := cardData["type_line"].(string); ok {
			typeLine = t
		}

		// Extract oracle text
		oracleText := ""
		if ot, ok := cardData["oracle_text"].(string); ok {
			oracleText = ot
		}

		// Extract all parts
		allParts := []interface{}{}
		if ap, ok := cardData["all_parts"].([]interface{}); ok {
			allParts = ap
		}

		card := ScryfallCard{
			ID:         cardData["id"].(string),
			Name:       cardData["name"].(string),
			ImageURIs:  imageURIs,
			ScryfallID: cardData["id"].(string),
			Rarity:     rarity,
			TypeLine:   typeLine,
			OracleText: oracleText,
			AllParts:   allParts,
		}

		cards = append(cards, card)
	}

	return cards, nil
}

func getRandomTokenFromSet(setCode string) (*ScryfallCard, error) {
	// Use Scryfall API to get tokens from the set
	url := fmt.Sprintf("https://api.scryfall.com/cards/search?q=set:t%s+game:paper+type:token&unique=prints", setCode)
	res, err := http.Get(url)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	// Parse the response
	var result map[string]interface{}
	if err := json.NewDecoder(res.Body).Decode(&result); err != nil {
		return nil, err
	}

	// Extract card data from the response
	cardsData, ok := result["data"].([]interface{})
	if !ok || len(cardsData) == 0 {
		return nil, fmt.Errorf("no tokens found in set %s", setCode)
	}

	// Pick a random token
	randomIndex := rand.Intn(len(cardsData))
	cardData := cardsData[randomIndex].(map[string]interface{})

	// Extract image URIs
	imageURIs := make(map[string]string)
	if uris, ok := cardData["image_uris"].(map[string]interface{}); ok {
		for k, v := range uris {
			if urlStr, ok := v.(string); ok {
				imageURIs[k] = urlStr
			}
		}
	}

	// Extract rarity
	rarity := "common"
	if r, ok := cardData["rarity"].(string); ok {
		rarity = r
	}

	// Extract type line
	typeLine := ""
	if t, ok := cardData["type_line"].(string); ok {
		typeLine = t
	}

	// Extract oracle text
	oracleText := ""
	if ot, ok := cardData["oracle_text"].(string); ok {
		oracleText = ot
	}

	// Extract all parts
	allParts := []interface{}{}
	if ap, ok := cardData["all_parts"].([]interface{}); ok {
		allParts = ap
	}

	token := &ScryfallCard{
		ID:         cardData["id"].(string),
		Name:       cardData["name"].(string),
		ImageURIs:  imageURIs,
		ScryfallID: cardData["id"].(string),
		Rarity:     rarity,
		TypeLine:   typeLine,
		OracleText: oracleText,
		AllParts:   allParts,
	}

	return token, nil
}

func getTokenByID(id string) (*ScryfallCard, error) {
	url := fmt.Sprintf("https://api.scryfall.com/cards/%s", id)
	res, err := http.Get(url)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	var cardData map[string]interface{}
	if err := json.NewDecoder(res.Body).Decode(&cardData); err != nil {
		return nil, err
	}

	// Extract image URIs
	imageURIs := make(map[string]string)
	if uris, ok := cardData["image_uris"].(map[string]interface{}); ok {
		for k, v := range uris {
			if urlStr, ok := v.(string); ok {
				imageURIs[k] = urlStr
			}
		}
	}

	// Extract rarity
	rarity := "common"
	if r, ok := cardData["rarity"].(string); ok {
		rarity = r
	}

	// Extract type line
	typeLine := ""
	if t, ok := cardData["type_line"].(string); ok {
		typeLine = t
	}

	// Extract oracle text
	oracleText := ""
	if ot, ok := cardData["oracle_text"].(string); ok {
		oracleText = ot
	}

	// Extract all parts
	allParts := []interface{}{}
	if ap, ok := cardData["all_parts"].([]interface{}); ok {
		allParts = ap
	}

	token := &ScryfallCard{
		ID:         cardData["id"].(string),
		Name:       cardData["name"].(string),
		ImageURIs:  imageURIs,
		ScryfallID: cardData["id"].(string),
		Rarity:     rarity,
		TypeLine:   typeLine,
		OracleText: oracleText,
		AllParts:   allParts,
	}

	return token, nil
}

// generateProperBoosterPack creates a booster pack with proper MTG distribution
func generateProperBoosterPack(setCode string) ([]ScryfallCard, error) {
	// Standard MTG booster distribution: 10 commons, 3 uncommons, 1 rare/mythic, 1 basic land
	var boosterCards []ScryfallCard

	// First, get a larger pool of cards from the set
	allCards, err := getRandomCardsFromSet(setCode, 100) // Get 100 cards to work with
	if err != nil {
		return nil, err
	}

	// Filter cards by rarity
	var commons, uncommons, raresMythics, basicLands []ScryfallCard

	for _, card := range allCards {
		// Check if it's a basic land
		if strings.Contains(strings.ToLower(card.TypeLine), "basic land") {
			basicLands = append(basicLands, card)
			continue
		}

		// Categorize by rarity
		switch card.Rarity {
		case "common":
			commons = append(commons, card)
		case "uncommon":
			uncommons = append(uncommons, card)
		case "rare", "mythic":
			raresMythics = append(raresMythics, card)
		}
	}

	// Build the booster pack according to standard distribution

	// Helper function to get random cards from a slice
	getRandomCards := func(source []ScryfallCard, count int) []ScryfallCard {
		if len(source) == 0 {
			return nil
		}

		// Fisher-Yates shuffle
		for i := len(source) - 1; i > 0; i-- {
			j := rand.Intn(i + 1)
			source[i], source[j] = source[j], source[i]
		}

		// Return first 'count' cards
		if count > len(source) {
			count = len(source)
		}
		return source[:count]
	}

	// 1. Add 10 commons (randomly selected)
	if len(commons) > 0 {
		selectedCommons := getRandomCards(commons, 10)
		boosterCards = append(boosterCards, selectedCommons...)
	}

	// 2. Add 3 uncommons (randomly selected)
	if len(uncommons) > 0 {
		selectedUncommons := getRandomCards(uncommons, 3)
		boosterCards = append(boosterCards, selectedUncommons...)
	}

	// 3. Add 1 rare or mythic (randomly selected, or fallback)
	if len(raresMythics) > 0 {
		selectedRares := getRandomCards(raresMythics, 1)
		boosterCards = append(boosterCards, selectedRares...)
	} else if len(uncommons) > 3 {
		// Fallback to another uncommon
		boosterCards = append(boosterCards, uncommons[3])
	} else if len(commons) > 10 {
		// Fallback to another common
		boosterCards = append(boosterCards, commons[10])
	}

	// 4. Add 1 basic land if available (randomly selected)
	if len(basicLands) > 0 {
		selectedLands := getRandomCards(basicLands, 1)
		boosterCards = append(boosterCards, selectedLands...)
	} else if len(commons) > 11 {
		// If no basic lands, add another common
		boosterCards = append(boosterCards, commons[11])
	}

	// Ensure we have exactly 14 cards
	if len(boosterCards) < 14 {
		// Fill with commons if we're short
		for i := len(boosterCards); i < 14 && i < len(commons); i++ {
			boosterCards = append(boosterCards, commons[i])
		}
	}

	// If we still don't have 14 cards, return what we have
	if len(boosterCards) > 14 {
		boosterCards = boosterCards[:14]
	}

	// Collect token IDs from all_parts of cards that have tokens
	var tokenIDSet = make(map[string]bool)
	for _, card := range boosterCards {
		for _, part := range card.AllParts {
			if p, ok := part.(map[string]interface{}); ok {
				if typ, ok := p["type_line"].(string); ok && strings.Contains(strings.ToLower(typ), "token") {
					if id, ok := p["id"].(string); ok {
						tokenIDSet[id] = true
					}
				}
			}
		}
	}

	var uniqueTokenIDs []string
	for id := range tokenIDSet {
		uniqueTokenIDs = append(uniqueTokenIDs, id)
	}

	// If INCLUDE_TOKEN is true, check if any card in the pack creates tokens, and if so, add a token
	if INCLUDE_TOKEN {
		hasTokenCreator := false
		for _, card := range boosterCards {
			if strings.Contains(strings.ToLower(card.OracleText), "token") {
				hasTokenCreator = true
				break
			}
		}
		if hasTokenCreator {
			var token *ScryfallCard
			var err error
			if len(uniqueTokenIDs) > 0 {
				randomID := uniqueTokenIDs[rand.Intn(len(uniqueTokenIDs))]
				token, err = getTokenByID(randomID)
			} else {
				token, err = getRandomTokenFromSet(setCode)
			}
			if err == nil {
				boosterCards = append(boosterCards, *token)
			} else {
				fmt.Printf("Warning: Could not get token for set %s: %v\n", setCode, err)
			}
		}
	}

	return boosterCards, nil
}

func generateBooster(i int, wg *sync.WaitGroup) (err error) {
	defer wg.Done()

	// Get cards for the booster pack with proper MTG booster distribution
	cards, err := generateProperBoosterPack(SET_CODE)
	if err != nil {
		fmt.Printf("Error getting cards for booster %d: %v\n", i, err)
		return err
	}

	var subWg sync.WaitGroup
	subWg.Add(len(cards))

	// Download all card images first
	var artFileNames []string
	for _, c := range cards {
		artFileName := "./cards/" + c.ID + ".png"
		artFileNames = append(artFileNames, artFileName)
		downloadArt(c, artFileName, &subWg)
	}

	subWg.Wait()

	// Generate multiple pages for the booster pack (9 cards per page)
	// Each card will be exactly 63.5x88.9mm at 300 DPI = 750x1050 pixels
	pageNum := 0
	for start := 0; start < len(artFileNames); start += 9 {
		end := start + 9
		if end > len(artFileNames) {
			end = len(artFileNames)
		}

		pageCards := artFileNames[start:end]
		if len(pageCards) == 0 {
			break
		}

		command := exec.Command("montage")
		command.Args = append(command.Args, pageCards...)

		// Set card dimensions to exactly 63.5x88.9mm at 300 DPI
		command.Args = append(command.Args,
			"-geometry", "750x1050",
			"-density", "300",
			"-tile", "3x3")

		outputFileName := "./boosters/booster" + strconv.Itoa(i) + "-" + strconv.Itoa(pageNum) + ".pdf"
		command.Args = append(command.Args, outputFileName)

		err = command.Start()
		if err != nil {
			return err
		}

		pageNum++
	}

	return nil
}

func main() {
	// Seed random number generator once at startup
	rand.Seed(time.Now().UnixNano())

	numBoosters := NUM_PLAYERS * BOOSTERS_PER_PLAYER
	fmt.Printf("Generating %d %s booster packs. ", numBoosters, SET_CODE)
	spin := spinner.New(spinner.CharSets[14], 50*time.Millisecond)
	spin.Start()

	// Concurrently generate boosters.
	var wg sync.WaitGroup
	wg.Add(numBoosters)
	for i := 0; i < numBoosters; i++ {
		go generateBooster(i, &wg)
	}

	wg.Wait()
	spin.Stop()
	fmt.Println(" Done!")
}
