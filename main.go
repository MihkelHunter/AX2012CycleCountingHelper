package main

import (
	"bufio"
	"bytes"
	"database/sql"
	_ "embed"
	"encoding/csv"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"text/template"

	_ "github.com/microsoft/go-mssqldb"
)

//TODO:
//[?]Tühjad asukohad leida tsooni järgi, mitte min/max. MK: Kas ikka on hea idee seda niimoodi lahendada.
//[X]Veenduda, et failid salvestatakse samasse kausta, kus on programm
//[X]Faili nimesse lisada timestamp formaadis AAAAKKPP_HH:MM:SS MK: Ei ole hea mõte. Kasutajad võivad vale failiga töölehti luua.

// https://github.com/microsoft/go-mssqldb
//

//go:embed scripts/laoseis.sql
var laoseis string

type SqlLaoseis struct {
	Tootekood    string
	TsoonID      string
	Ladu         string
	Laokoht      string
	ProfiiliTyyp string
	LaoOlek      string
	KogusLaos    float64
	KogusVaba    float64
	ReservFyys   float64
	Kaust        string
}

type SqlTemplate struct {
	PartAccount  string
	InventStatus string
}

/*var uniquePairs []struct {
	Ladu    string
	Laokoht string
}*/

func isWMSLocationBodyOdd(Laokoht string) bool {
	locationBody := strings.Split(Laokoht, "-")
	locationBodyNumber := locationBody[1]
	locationBodyNumberInt, err := strconv.Atoi(locationBodyNumber)
	if err != nil {
		log.Fatal("Error converting location body number to integer:", err)
	}
	return locationBodyNumberInt%2 != 0
}

func renderSQLTemplate(tmplContent string, data any) (string, error) {
	//tmpl, err := template.ParseFiles(filename)
	tmpl, err := template.New("laoseis").Parse(tmplContent)

	if err != nil {
		return "", err
	}
	var query bytes.Buffer
	err = tmpl.Execute(&query, data)
	if err != nil {
		return "", err
	}
	return query.String(), nil
}

func writeCSVFile(filename string, data []SqlLaoseis) error {

	file, err := os.Create(filename)
	if err != nil {
		log.Fatal("Cannot create file:", err)
	}
	defer file.Close()

	writer := csv.NewWriter(file)
	defer writer.Flush()

	header := []string{
		"Tootekood", "TsoonID", "Ladu", "Laokoht", "ProfiiliTyyp", "LaoOlek",
		"KogusLaos", "KogusVaba", "ReservFyys",
	}
	if err := writer.Write(header); err != nil {
		log.Fatal("Cannot write header to file:", err)
	}

	for _, r := range data {
		record := []string{
			r.Tootekood,
			r.TsoonID,
			r.Ladu,
			r.Laokoht,
			r.ProfiiliTyyp,
			r.LaoOlek,
			fmt.Sprintf("%.2f", r.KogusLaos),
			fmt.Sprintf("%.2f", r.KogusVaba),
			fmt.Sprintf("%.2f", r.ReservFyys),
			"", //Vaikimisi tühi Kaust väärtus
		}

		if err := writer.Write(record); err != nil {
			log.Fatal("Cannot write record to file:", err)
		}
	}

	fmt.Println("CSV file edukalt loodud.", filename)
	return nil
}

func uniqueLocationsToCSV(baseFilename string, data []SqlLaoseis) {
	grouped := map[string][]SqlLaoseis{
		"PICK":  {},
		"BULK":  {},
		"OTHER": {},
	}

	for _, r := range data {
		switch r.ProfiiliTyyp {
		case "PICK":
			locationBody := strings.Split(r.Laokoht, "-")
			locationAisle := locationBody[0]
			kaust := fmt.Sprintf("%s%s", locationAisle, " - AKTIIVID")
			r.Kaust = kaust
			grouped["PICK"] = append(grouped["PICK"], r)
		case "BULK":
			if isWMSLocationBodyOdd(r.Laokoht) {
				locationBody := strings.Split(r.Laokoht, "-")
				locationAisle := locationBody[0]
				kaust := fmt.Sprintf("%s%s", locationAisle, " PAARITU")
				r.Kaust = kaust
				// fmt.Println("Kaust:", r.Kaust)
			} else {
				locationBody := strings.Split(r.Laokoht, "-")
				locationAisle := locationBody[0]
				Kaust := fmt.Sprintf("%s%s", locationAisle, " PAARIS")
				r.Kaust = Kaust
				// fmt.Println("Kaust:", r.Kaust)
			}
			grouped["BULK"] = append(grouped["BULK"], r)
		default:
			r.Kaust = "1"
			grouped["OTHER"] = append(grouped["OTHER"], r)
		}
	}

	writeUnique := func(filename string, records []SqlLaoseis) {
		file, err := os.Create(filename)
		if err != nil {
			log.Fatal("Cannot create file:", err)
		}
		defer file.Close()

		writer := csv.NewWriter(file)
		writer.UseCRLF = true
		defer writer.Flush()

		if err := writer.Write([]string{"Ladu", "Laokoht", "Kaust"}); err != nil {
			log.Fatal("Cannot write header to file:", err)
		}

		unique := make(map[string]struct{})
		for _, r := range records {
			key := r.Ladu + "|" + r.Laokoht
			if _, exists := unique[key]; !exists {
				unique[key] = struct{}{}
				if err := writer.Write([]string{r.Ladu, r.Laokoht, r.Kaust}); err != nil {
					log.Fatal("Cannot write record to file:", err)
				}
			}
		}
		fmt.Println("CSV file edukalt loodud:", filename)
	}

	if len(grouped["PICK"]) > 0 {
		writeUnique(fmt.Sprintf("%s_PICK.csv", baseFilename), grouped["PICK"])
	}
	if len(grouped["BULK"]) > 0 {
		writeUnique(fmt.Sprintf("%s_BULK.csv", baseFilename), grouped["BULK"])
	}
	if len(grouped["OTHER"]) > 0 {
		writeUnique(fmt.Sprintf("%s_OTHER.csv", baseFilename), grouped["OTHER"])
	}
}

func main() {
	connectString := "sqlserver://FLORA?database=AX6_LIVE&trusted_connection=yes"
	db, err := sql.Open("mssql", connectString)
	if err != nil {
		fmt.Println("Error opening database:", err)
		return
	}
	defer db.Close()

	err = db.Ping()
	if err != nil {
		panic(err.Error())
	}
	//fmt.Println("Connected to the database successfully!")

	var p SqlTemplate
	reader := bufio.NewReader(os.Stdin)

	partnersClean := []string{}
	for {
		fmt.Println("Sisesta partneri tunnused (eralda komaga):")

		input, _ := reader.ReadString('\n')
		input = strings.TrimSpace(input)

		if input == "" {
			fmt.Println("Partneri tunnus peab olema täidetud. Proovi uuesti.")
			continue
		}
		if len(input) < 4 {
			fmt.Printf("Partneri tunnus: '%s' on vigane!\n", input)
			continue
		}

		partners := strings.Split(input, ",")
		valid := true
		for i, f := range partners {
			f = strings.TrimSpace(f)

			if len(f) < 4 {
				fmt.Printf("Partneri tunnus: '%s' on vigane!\n", f)
				valid = false
				break
			}
			partners[i] = fmt.Sprintf("'%s'", f)
			partnersClean = append(partnersClean, strings.ToUpper(f))

		}

		if !valid {
			continue
		}

		sqlPartners := fmt.Sprintf("(%s)", strings.Join(partners, ","))
		p.PartAccount = sqlPartners

		break
	}

	fmt.Println("Sisesta laoolekud, mida soovid välistada (eralda komaga):")
	input, err := reader.ReadString('\n')
	if err != nil {
		log.Fatalf("Viga andmete lugemisel: %s", err)
	}

	input = strings.TrimSpace(input)

	statuses := strings.Split(input, ",")
	for i, f := range statuses {
		statuses[i] = fmt.Sprintf("'%s'", strings.TrimSpace(f))
	}
	sqlStatuses := fmt.Sprintf("(%s)", strings.Join(statuses, ","))
	p.InventStatus = sqlStatuses

	query, err := renderSQLTemplate(laoseis, p)
	if err != nil {
		panic(err.Error())
	}
	fmt.Println("Laoseisu päring tehtud partneritele:", p.PartAccount)

	rows, err := db.Query(query)
	if err != nil {
		panic(err.Error())
	}
	defer rows.Close()

	var q SqlLaoseis
	var data []SqlLaoseis
	for rows.Next() {
		err := rows.Scan(&q.Tootekood,
			&q.TsoonID,
			&q.Ladu,
			&q.Laokoht,
			&q.ProfiiliTyyp,
			&q.LaoOlek,
			&q.KogusLaos,
			&q.KogusVaba,
			&q.ReservFyys)
		if err != nil {
			//panic(err)
			//Hetkel luban err väärtusi, kuna rows.Scan tagastab vea, kui leitakse SQList NULL väärtus.
			//Tuleks luua nullable string type, et probleemi vältida.
		}
		data = append(data, q)
		defer rows.Close()
	}

	joinedForFile := strings.Join(partnersClean, "_")

	filename := fmt.Sprintf("laoseis_%s.csv", joinedForFile)
	uniqueLocationsFilename := fmt.Sprintf("unikaalsedAsukohad_%s", joinedForFile)

	writeCSVFile(filename, data)
	uniqueLocationsToCSV(uniqueLocationsFilename, data)

	fmt.Println("\n\n\nVajuta Enter, et programm sulgeda...")
	bufio.NewReader(os.Stdin).ReadBytes('\n')
}
